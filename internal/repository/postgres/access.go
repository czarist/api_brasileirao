package postgres

import (
	"context"
	"time"

	"github.com/czarist/api_brasileirao/internal/domain"
	"github.com/jackc/pgx/v5"
)

// UseKey counts one request for the account that owns keyHash on day (UTC)
// and returns the new count. A revoked key, a disabled account, or an unknown
// hash returns domain.ErrNotFound and counts nothing.
func (s *Store) UseKey(ctx context.Context, keyHash []byte, day time.Time, defaultLimit int) (domain.KeyUse, error) {
	var use domain.KeyUse
	err := s.pool.QueryRow(ctx, `
		WITH k AS (
			SELECT k.id, k.account_id, COALESCE(a.daily_limit, $3) AS lim
			FROM api_keys k
			JOIN accounts a ON a.id = k.account_id
			WHERE k.key_hash = $1 AND k.revoked_at IS NULL AND a.disabled_at IS NULL
		), touched AS (
			UPDATE api_keys SET last_used_at = now()
			FROM k
			WHERE api_keys.id = k.id
			  AND (api_keys.last_used_at IS NULL OR api_keys.last_used_at < now() - interval '1 minute')
		), used AS (
			INSERT INTO api_usage (account_id, day, request_count)
			SELECT account_id, $2::date, 1 FROM k
			ON CONFLICT (account_id, day) DO UPDATE SET request_count = api_usage.request_count + 1
			RETURNING request_count
		)
		SELECT k.account_id, k.lim, used.request_count FROM k, used`,
		keyHash, utcDay(day), defaultLimit,
	).Scan(&use.AccountID, &use.Limit, &use.Count)
	if err != nil {
		return domain.KeyUse{}, unavailable(err)
	}
	return use, nil
}

// UpsertGitHubAccount creates or refreshes the account for a GitHub user.
// A disabled account returns domain.ErrNotFound.
func (s *Store) UpsertGitHubAccount(ctx context.Context, githubID int64, login string) (domain.Account, error) {
	var account domain.Account
	var disabled bool
	err := s.pool.QueryRow(ctx, `
		INSERT INTO accounts (github_id, github_login) VALUES ($1, $2)
		ON CONFLICT (github_id) DO UPDATE SET github_login = EXCLUDED.github_login
		RETURNING id, github_id, github_login, daily_limit, created_at, disabled_at IS NOT NULL`,
		githubID, login,
	).Scan(&account.ID, &account.GitHubID, &account.GitHubLogin, &account.DailyLimit, &account.CreatedAt, &disabled)
	if err != nil {
		return domain.Account{}, unavailable(err)
	}
	if disabled {
		return domain.Account{}, domain.ErrNotFound
	}
	return account, nil
}

// CreateSession stores a portal session and removes expired ones.
func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, accountID int64, expires time.Time) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM portal_sessions WHERE expires_at < now()`); err != nil {
		return unavailable(err)
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO portal_sessions (token_hash, account_id, expires_at) VALUES ($1, $2, $3)`,
		tokenHash, accountID, expires.UTC()); err != nil {
		return unavailable(err)
	}
	return nil
}

// SessionAccount returns the enabled account behind a live session.
func (s *Store) SessionAccount(ctx context.Context, tokenHash []byte) (domain.Account, error) {
	var account domain.Account
	err := s.pool.QueryRow(ctx, `
		SELECT a.id, a.github_id, a.github_login, a.daily_limit, a.created_at
		FROM portal_sessions s
		JOIN accounts a ON a.id = s.account_id
		WHERE s.token_hash = $1 AND s.expires_at > now() AND a.disabled_at IS NULL`,
		tokenHash,
	).Scan(&account.ID, &account.GitHubID, &account.GitHubLogin, &account.DailyLimit, &account.CreatedAt)
	if err != nil {
		return domain.Account{}, unavailable(err)
	}
	return account, nil
}

// DeleteSession ends a portal session. A missing session is not an error.
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM portal_sessions WHERE token_hash = $1`, tokenHash); err != nil {
		return unavailable(err)
	}
	return nil
}

// ListKeys returns an account's keys, newest first, revoked ones included.
func (s *Store) ListKeys(ctx context.Context, accountID int64) ([]domain.APIKey, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, display_prefix, created_at, last_used_at, revoked_at
		FROM api_keys WHERE account_id = $1
		ORDER BY created_at DESC, id DESC`, accountID)
	if err != nil {
		return nil, unavailable(err)
	}
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.APIKey, error) {
		var key domain.APIKey
		err := row.Scan(&key.ID, &key.Name, &key.Display, &key.CreatedAt, &key.LastUsedAt, &key.RevokedAt)
		return key, err
	})
	if err != nil {
		return nil, unavailable(err)
	}
	return keys, nil
}

// CreateKey stores a key unless the account already has maxActive active keys.
func (s *Store) CreateKey(ctx context.Context, accountID int64, name, display string, keyHash []byte, maxActive int) (domain.APIKey, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.APIKey{}, unavailable(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Serialize key creation per account so two requests cannot both pass the count.
	if _, err := tx.Exec(ctx, `SELECT id FROM accounts WHERE id = $1 FOR UPDATE`, accountID); err != nil {
		return domain.APIKey{}, unavailable(err)
	}
	var active int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM api_keys WHERE account_id = $1 AND revoked_at IS NULL`, accountID).Scan(&active); err != nil {
		return domain.APIKey{}, unavailable(err)
	}
	if active >= maxActive {
		return domain.APIKey{}, domain.ErrKeyLimit
	}
	key := domain.APIKey{Name: name, Display: display}
	if err := tx.QueryRow(ctx, `
		INSERT INTO api_keys (account_id, name, display_prefix, key_hash) VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`, accountID, name, display, keyHash).Scan(&key.ID, &key.CreatedAt); err != nil {
		return domain.APIKey{}, unavailable(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.APIKey{}, unavailable(err)
	}
	return key, nil
}

// RevokeKey revokes one of the account's active keys.
func (s *Store) RevokeKey(ctx context.Context, accountID, keyID int64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE api_keys SET revoked_at = now()
		WHERE id = $1 AND account_id = $2 AND revoked_at IS NULL`, keyID, accountID)
	if err != nil {
		return unavailable(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// Usage returns the account's daily counts from since (UTC day) onward, oldest first.
// Days without requests are omitted.
func (s *Store) Usage(ctx context.Context, accountID int64, since time.Time) ([]domain.UsageDay, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT day, request_count FROM api_usage
		WHERE account_id = $1 AND day >= $2::date
		ORDER BY day`, accountID, utcDay(since))
	if err != nil {
		return nil, unavailable(err)
	}
	days, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.UsageDay, error) {
		var day domain.UsageDay
		err := row.Scan(&day.Day, &day.Count)
		return day, err
	})
	if err != nil {
		return nil, unavailable(err)
	}
	return days, nil
}

// DeleteAccount removes the account with its keys, usage, and sessions.
func (s *Store) DeleteAccount(ctx context.Context, accountID int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM accounts WHERE id = $1`, accountID)
	if err != nil {
		return unavailable(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func utcDay(t time.Time) string {
	return t.UTC().Format(time.DateOnly)
}
