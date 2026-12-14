package domain

import (
	"errors"
	"time"
)

// ErrKeyLimit means an account already has the maximum number of active keys.
var ErrKeyLimit = errors.New("active key limit reached")

// Account is a portal user signed in through GitHub.
type Account struct {
	ID          int64
	GitHubID    int64
	GitHubLogin string
	// DailyLimit is the account override, or nil for the configured default.
	DailyLimit *int
	CreatedAt  time.Time
}

// APIKey is a stored key. The plain key is never stored.
type APIKey struct {
	ID         int64
	Name       string
	Display    string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// KeyUse is the result of counting one request against an account's quota.
type KeyUse struct {
	AccountID int64
	Limit     int
	Count     int
}

// UsageDay is the request count for one UTC day.
type UsageDay struct {
	Day   time.Time
	Count int
}
