package httpapi

import (
	"context"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/czarist/api_brasileirao/internal/apikey"
	"github.com/czarist/api_brasileirao/internal/domain"
)

// Access counts keyed requests. Implementations must not call the source site.
type Access interface {
	// UseKey counts one request for the key's account on day (UTC) and returns
	// the account limit and the new count. An unknown or revoked key returns
	// domain.ErrNotFound.
	UseKey(ctx context.Context, keyHash []byte, day time.Time, defaultLimit int) (domain.KeyUse, error)
}

// maxAnonClients bounds the in-memory anonymous counter. A new client that
// arrives when the table is full is refused until the next UTC day.
const maxAnonClients = 100000

// admit applies the per-second limit and the daily quota to an /api/ request.
// It writes the rejection and returns false when the request must stop.
func (h *Handler) admit(w http.ResponseWriter, r *http.Request, id string) bool {
	now := h.options.Now().UTC()
	reset := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
	plain, present, valid := apikey.FromHeader(r.Header.Get("Authorization"))
	if present && (!valid || h.options.Access == nil) {
		rejectKey(w, id)
		return false
	}
	client := anonClient(clientIP(r, h.options.TrustProxy))
	var hash []byte
	bucket := "ip:" + client
	if valid {
		hash = apikey.Hash(plain)
		bucket = "key:" + hex.EncodeToString(hash[:8])
	}
	if !h.limits.allow(bucket) {
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests", id)
		return false
	}

	var limit, count int
	switch {
	case valid:
		use, err := h.options.Access.UseKey(r.Context(), hash, now, h.options.KeyDailyLimit)
		if errors.Is(err, domain.ErrNotFound) {
			rejectKey(w, id)
			return false
		}
		if err != nil {
			h.options.Log.Error("api key check failed", "request_id", id, "error", err.Error())
			writeError(w, http.StatusServiceUnavailable, "unavailable", "database is unavailable", id)
			return false
		}
		limit, count = use.Limit, use.Count
	case h.options.RequireKey:
		w.Header().Set("WWW-Authenticate", `Bearer realm="api"`)
		writeError(w, http.StatusUnauthorized, "api_key_required", "an API key is required", id)
		return false
	case h.options.AnonDailyLimit > 0:
		limit, count = h.options.AnonDailyLimit, h.anon.add(client, now)
	default:
		return true
	}

	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(max(limit-count, 0)))
	w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
	if count > limit {
		w.Header().Set("Retry-After", strconv.Itoa(int(reset.Sub(now).Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "quota_exceeded", "daily request quota exceeded", id)
		return false
	}
	return true
}

func rejectKey(w http.ResponseWriter, id string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="api", error="invalid_token"`)
	writeError(w, http.StatusUnauthorized, "invalid_api_key", "the API key is invalid or revoked", id)
}

// anonClient groups IPv6 clients by /64, the block a single host usually holds.
func anonClient(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() != nil {
		return ip
	}
	return parsed.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// dailyCounter counts anonymous requests per client for the current UTC day.
// It lives in memory, so a restart resets it and replicas do not share it.
type dailyCounter struct {
	mu     sync.Mutex
	day    string
	counts map[string]int
}

func (c *dailyCounter) add(client string, now time.Time) int {
	day := now.UTC().Format(time.DateOnly)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.day != day || c.counts == nil {
		c.day = day
		c.counts = map[string]int{}
	}
	count, ok := c.counts[client]
	if !ok && len(c.counts) >= maxAnonClients {
		return int(^uint(0) >> 1)
	}
	count++
	c.counts[client] = count
	return count
}
