package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/czarist/api_brasileirao/internal/apikey"
	"github.com/czarist/api_brasileirao/internal/domain"
)

type fakeAccess struct {
	hash  []byte
	limit int
	count int
	err   error
	days  []time.Time
}

func (f *fakeAccess) UseKey(ctx context.Context, hash []byte, day time.Time, defaultLimit int) (domain.KeyUse, error) {
	if f.err != nil {
		return domain.KeyUse{}, f.err
	}
	if !bytes.Equal(hash, f.hash) {
		return domain.KeyUse{}, domain.ErrNotFound
	}
	f.days = append(f.days, day)
	f.count++
	limit := f.limit
	if limit == 0 {
		limit = defaultLimit
	}
	return domain.KeyUse{AccountID: 1, Limit: limit, Count: f.count}, nil
}

var quotaNow = time.Date(2026, 12, 14, 23, 0, 0, 0, time.UTC)

func quotaHandler(access *fakeAccess, opts Options) *Handler {
	opts.CORSOrigins = []string{"*"}
	opts.RateRPS = 1000
	opts.RateBurst = 1000
	opts.Now = func() time.Time { return quotaNow }
	if access != nil {
		opts.Access = access
	}
	return New(fakeReader{}, opts)
}

func getWith(t *testing.T, h http.Handler, path, auth, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if remote != "" {
		req.RemoteAddr = remote
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestKeyedQuota(t *testing.T) {
	key, _ := apikey.New()
	access := &fakeAccess{hash: key.Hash}
	h := quotaHandler(access, Options{KeyDailyLimit: 2, AnonDailyLimit: 100})
	auth := "Bearer " + key.Plain
	reset := strconv.FormatInt(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC).Unix(), 10)

	first := getWith(t, h, "/api/v1/competitions", auth, "")
	if first.Code != 200 || first.Header().Get("X-RateLimit-Limit") != "2" || first.Header().Get("X-RateLimit-Remaining") != "1" || first.Header().Get("X-RateLimit-Reset") != reset {
		t.Fatalf("first = %d %v", first.Code, first.Header())
	}
	if getWith(t, h, "/api/v1/competitions", auth, "").Code != 200 {
		t.Fatal("second request refused")
	}
	over := getWith(t, h, "/api/v1/competitions", auth, "")
	if over.Code != 429 || jsonField(t, over, "code") != "quota_exceeded" || over.Header().Get("X-RateLimit-Remaining") != "0" || over.Header().Get("Retry-After") != "3601" {
		t.Fatalf("over = %d %s %v", over.Code, over.Body.String(), over.Header())
	}
	if !access.days[0].Equal(quotaNow) {
		t.Fatalf("day = %v", access.days[0])
	}
	if getWith(t, h, "/health/live", auth, "").Code != 200 || len(access.days) != 3 {
		t.Fatal("health was counted")
	}
}

func TestInvalidKeysAreRefused(t *testing.T) {
	key, _ := apikey.New()
	other, _ := apikey.New()
	access := &fakeAccess{hash: key.Hash}
	h := quotaHandler(access, Options{AnonDailyLimit: 100})
	for _, auth := range []string{"Bearer " + other.Plain, "Bearer nope", "Basic abc"} {
		rec := getWith(t, h, "/api/v1/competitions", auth, "")
		if rec.Code != 401 || jsonField(t, rec, "code") != "invalid_api_key" || rec.Header().Get("WWW-Authenticate") == "" {
			t.Fatalf("%q = %d %s", auth, rec.Code, rec.Body.String())
		}
	}
	access.err = errors.New("dial tcp: refused")
	if rec := getWith(t, h, "/api/v1/competitions", "Bearer "+key.Plain, ""); rec.Code != 503 {
		t.Fatalf("db down = %d", rec.Code)
	}
	noAccess := quotaHandler(nil, Options{})
	if rec := getWith(t, noAccess, "/api/v1/competitions", "Bearer "+key.Plain, ""); rec.Code != 401 {
		t.Fatalf("keys disabled = %d", rec.Code)
	}
}

func TestAnonymousQuota(t *testing.T) {
	h := quotaHandler(nil, Options{AnonDailyLimit: 2})
	for i := 0; i < 2; i++ {
		if rec := getWith(t, h, "/api/v1/competitions", "", "203.0.113.5:1000"); rec.Code != 200 {
			t.Fatalf("request %d = %d", i, rec.Code)
		}
	}
	if rec := getWith(t, h, "/api/v1/competitions", "", "203.0.113.5:2000"); rec.Code != 429 || jsonField(t, rec, "code") != "quota_exceeded" {
		t.Fatalf("third = %d", rec.Code)
	}
	if rec := getWith(t, h, "/api/v1/competitions", "", "203.0.113.6:1000"); rec.Code != 200 || rec.Header().Get("X-RateLimit-Remaining") != "1" {
		t.Fatalf("other client = %d", rec.Code)
	}
	// Two addresses in the same IPv6 /64 share the quota.
	getWith(t, h, "/api/v1/competitions", "", "[2001:db8::1]:1")
	getWith(t, h, "/api/v1/competitions", "", "[2001:db8::2]:1")
	if rec := getWith(t, h, "/api/v1/competitions", "", "[2001:db8::3]:1"); rec.Code != 429 {
		t.Fatalf("ipv6 /64 = %d", rec.Code)
	}
	quotaNow = quotaNow.Add(2 * time.Hour)
	defer func() { quotaNow = quotaNow.Add(-2 * time.Hour) }()
	if rec := getWith(t, h, "/api/v1/competitions", "", "203.0.113.5:1000"); rec.Code != 200 {
		t.Fatalf("next day = %d", rec.Code)
	}
}

func TestRequireKey(t *testing.T) {
	h := quotaHandler(&fakeAccess{}, Options{RequireKey: true})
	rec := getWith(t, h, "/api/v1/competitions", "", "")
	if rec.Code != 401 || jsonField(t, rec, "code") != "api_key_required" {
		t.Fatalf("anonymous = %d %s", rec.Code, rec.Body.String())
	}
	if getWith(t, h, "/docs", "", "").Code != 200 {
		t.Fatal("docs need a key")
	}
}

func TestCORSAllowsAuthorization(t *testing.T) {
	h := quotaHandler(nil, Options{})
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/competitions", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 || !bytes.Contains([]byte(rec.Header().Get("Access-Control-Allow-Headers")), []byte("Authorization")) ||
		!bytes.Contains([]byte(rec.Header().Get("Access-Control-Expose-Headers")), []byte("X-RateLimit-Remaining")) {
		t.Fatalf("preflight = %d %v", rec.Code, rec.Header())
	}
}
