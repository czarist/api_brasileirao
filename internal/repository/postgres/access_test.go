package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/czarist/api_brasileirao/internal/apikey"
	"github.com/czarist/api_brasileirao/internal/domain"
)

func TestAccessKeysQuotaAndSessions(t *testing.T) {
	store, pool := newTestStore(t)
	ctx := context.Background()
	day := time.Date(2026, 12, 14, 23, 30, 0, 0, time.FixedZone("BRT", -3*3600))

	account, err := store.UpsertGitHubAccount(ctx, 42, "octo")
	if err != nil {
		t.Fatal(err)
	}
	again, err := store.UpsertGitHubAccount(ctx, 42, "octo-renamed")
	if err != nil || again.ID != account.ID || again.GitHubLogin != "octo-renamed" || again.DailyLimit != nil {
		t.Fatalf("upsert = %+v %v", again, err)
	}

	first, _ := apikey.New()
	second, _ := apikey.New()
	stored, err := store.CreateKey(ctx, account.ID, "laptop", first.Display, first.Hash, 1)
	if err != nil || stored.ID == 0 {
		t.Fatalf("create = %+v %v", stored, err)
	}
	if _, err := store.CreateKey(ctx, account.ID, "server", second.Display, second.Hash, 1); !errors.Is(err, domain.ErrKeyLimit) {
		t.Fatalf("second key = %v", err)
	}

	for want := 1; want <= 2; want++ {
		use, err := store.UseKey(ctx, first.Hash, day, 5)
		if err != nil || use.AccountID != account.ID || use.Limit != 5 || use.Count != want {
			t.Fatalf("use %d = %+v %v", want, use, err)
		}
	}
	if _, err := store.UseKey(ctx, second.Hash, day, 5); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown key = %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE accounts SET daily_limit = 50 WHERE id = $1`, account.ID); err != nil {
		t.Fatal(err)
	}
	if use, err := store.UseKey(ctx, first.Hash, day, 5); err != nil || use.Limit != 50 || use.Count != 3 {
		t.Fatalf("override = %+v %v", use, err)
	}
	usage, err := store.Usage(ctx, account.ID, day.Add(-24*time.Hour))
	// 23:30 at UTC-3 is the next UTC day.
	if err != nil || len(usage) != 1 || usage[0].Count != 3 || usage[0].Day.Format(time.DateOnly) != "2026-12-15" {
		t.Fatalf("usage = %+v %v", usage, err)
	}
	keys, err := store.ListKeys(ctx, account.ID)
	if err != nil || len(keys) != 1 || keys[0].LastUsedAt == nil || keys[0].Display != first.Display {
		t.Fatalf("keys = %+v %v", keys, err)
	}

	if err := store.RevokeKey(ctx, account.ID+1, stored.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoke by another account = %v", err)
	}
	if err := store.RevokeKey(ctx, account.ID, stored.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UseKey(ctx, first.Hash, day, 5); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("revoked key = %v", err)
	}
	if _, err := store.CreateKey(ctx, account.ID, "server", second.Display, second.Hash, 1); err != nil {
		t.Fatalf("key after revoke = %v", err)
	}

	token := apikey.Hash("session-token")
	if err := store.CreateSession(ctx, token, account.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := store.SessionAccount(ctx, token); err != nil || got.ID != account.ID {
		t.Fatalf("session = %+v %v", got, err)
	}
	expired := apikey.Hash("expired")
	if err := store.CreateSession(ctx, expired, account.ID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SessionAccount(ctx, expired); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expired session = %v", err)
	}
	if err := store.DeleteSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SessionAccount(ctx, token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted session = %v", err)
	}

	if _, err := pool.Exec(ctx, `UPDATE accounts SET disabled_at = now() WHERE id = $1`, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UseKey(ctx, second.Hash, day, 5); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled account key = %v", err)
	}
	if _, err := store.UpsertGitHubAccount(ctx, 42, "octo"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled login = %v", err)
	}

	if err := store.DeleteAccount(ctx, account.ID); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM api_keys) + (SELECT count(*) FROM api_usage) + (SELECT count(*) FROM portal_sessions)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows left = %d %v", left, err)
	}
}
