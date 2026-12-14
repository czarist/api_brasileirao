package portal

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/czarist/api_brasileirao/internal/apikey"
	"github.com/czarist/api_brasileirao/internal/domain"
)

const publicURL = "https://portal.example.com"

type memStore struct {
	accounts map[int64]domain.Account
	sessions map[string]int64
	keys     map[int64][]domain.APIKey
	usage    []domain.UsageDay
	nextID   int64
}

func newMemStore() *memStore {
	return &memStore{accounts: map[int64]domain.Account{}, sessions: map[string]int64{}, keys: map[int64][]domain.APIKey{}}
}

func (m *memStore) UpsertGitHubAccount(ctx context.Context, githubID int64, login string) (domain.Account, error) {
	for id, account := range m.accounts {
		if account.GitHubID == githubID {
			account.GitHubLogin = login
			m.accounts[id] = account
			return account, nil
		}
	}
	m.nextID++
	account := domain.Account{ID: m.nextID, GitHubID: githubID, GitHubLogin: login, CreatedAt: time.Now()}
	m.accounts[account.ID] = account
	return account, nil
}
func (m *memStore) CreateSession(ctx context.Context, hash []byte, accountID int64, expires time.Time) error {
	m.sessions[hex.EncodeToString(hash)] = accountID
	return nil
}
func (m *memStore) SessionAccount(ctx context.Context, hash []byte) (domain.Account, error) {
	id, ok := m.sessions[hex.EncodeToString(hash)]
	if !ok {
		return domain.Account{}, domain.ErrNotFound
	}
	account, ok := m.accounts[id]
	if !ok {
		return domain.Account{}, domain.ErrNotFound
	}
	return account, nil
}
func (m *memStore) DeleteSession(ctx context.Context, hash []byte) error {
	delete(m.sessions, hex.EncodeToString(hash))
	return nil
}
func (m *memStore) ListKeys(ctx context.Context, accountID int64) ([]domain.APIKey, error) {
	return m.keys[accountID], nil
}
func (m *memStore) CreateKey(ctx context.Context, accountID int64, name, display string, hash []byte, maxActive int) (domain.APIKey, error) {
	active := 0
	for _, key := range m.keys[accountID] {
		if key.RevokedAt == nil {
			active++
		}
	}
	if active >= maxActive {
		return domain.APIKey{}, domain.ErrKeyLimit
	}
	m.nextID++
	key := domain.APIKey{ID: m.nextID, Name: name, Display: display, CreatedAt: time.Now()}
	m.keys[accountID] = append(m.keys[accountID], key)
	return key, nil
}
func (m *memStore) RevokeKey(ctx context.Context, accountID, keyID int64) error {
	for i, key := range m.keys[accountID] {
		if key.ID == keyID && key.RevokedAt == nil {
			now := time.Now()
			m.keys[accountID][i].RevokedAt = &now
			return nil
		}
	}
	return domain.ErrNotFound
}
func (m *memStore) Usage(ctx context.Context, accountID int64, since time.Time) ([]domain.UsageDay, error) {
	return m.usage, nil
}
func (m *memStore) DeleteAccount(ctx context.Context, accountID int64) error {
	delete(m.accounts, accountID)
	return nil
}

func fakeGitHub(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			_ = r.ParseForm()
			if r.Form.Get("client_secret") != "secret" || r.Form.Get("code") != "good" || r.Form.Get("redirect_uri") != publicURL+"/auth/github/callback" {
				_, _ = w.Write([]byte(`{"error":"bad_verification_code"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"gho_test","token_type":"bearer"}`))
		case "/user":
			if r.Header.Get("Authorization") != "Bearer gho_test" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":583231,"login":"octocat"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func newTestHandler(t *testing.T, store Store, static string) *Handler {
	t.Helper()
	gh := fakeGitHub(t)
	t.Cleanup(gh.Close)
	return New(store, Options{
		PublicURL:     publicURL,
		APIURL:        "https://api.example.com",
		ClientID:      "client",
		ClientSecret:  "secret",
		CookieSecure:  true,
		MaxKeys:       2,
		KeyDailyLimit: 1000,
		StaticDir:     static,
		GitHubWebURL:  gh.URL,
		GitHubAPIURL:  gh.URL,
		Now:           func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) },
		Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func do(t *testing.T, h http.Handler, method, target, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if method != http.MethodGet {
		req.Header.Set("Origin", publicURL)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func signIn(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	login := do(t, h, http.MethodGet, "/auth/github/login", "")
	state := cookieNamed(login, stateCookie)
	if login.Code != http.StatusFound || state == nil || !state.HttpOnly || !state.Secure {
		t.Fatalf("login = %d %v", login.Code, login.Header())
	}
	location, _ := url.Parse(login.Header().Get("Location"))
	if location.Query().Get("state") != state.Value || location.Query().Get("client_id") != "client" {
		t.Fatalf("authorize = %s", location)
	}
	callback := do(t, h, http.MethodGet, "/auth/github/callback?code=good&state="+state.Value, "", state)
	session := cookieNamed(callback, sessionCookie)
	if callback.Header().Get("Location") != publicURL+"/dashboard" || session == nil || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("callback = %d %v", callback.Code, callback.Header())
	}
	return session
}

func TestSignInFailures(t *testing.T) {
	h := newTestHandler(t, newMemStore(), "")
	state := &http.Cookie{Name: stateCookie, Value: "abc"}
	for _, target := range []string{
		"/auth/github/callback?code=good&state=other",
		"/auth/github/callback?code=bad&state=abc",
		"/auth/github/callback?state=abc",
	} {
		rec := do(t, h, http.MethodGet, target, "", state)
		if rec.Header().Get("Location") != publicURL+"/?login=failed" || cookieNamed(rec, sessionCookie) != nil {
			t.Fatalf("%s = %v", target, rec.Header())
		}
	}
	if rec := do(t, h, http.MethodGet, "/auth/github/callback?code=good&state=abc", ""); rec.Header().Get("Location") != publicURL+"/?login=failed" {
		t.Fatal("callback without state cookie was accepted")
	}
}

func TestKeysUsageAndLogout(t *testing.T) {
	store := newMemStore()
	h := newTestHandler(t, store, "")
	if rec := do(t, h, http.MethodGet, "/portal/api/me", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous me = %d", rec.Code)
	}
	session := signIn(t, h)
	store.usage = []domain.UsageDay{{Day: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), Count: 7}}

	me := do(t, h, http.MethodGet, "/portal/api/me", "", session)
	if me.Code != 200 || !strings.Contains(me.Body.String(), `"login":"octocat"`) || !strings.Contains(me.Body.String(), `"used_today":7`) || !strings.Contains(me.Body.String(), `"daily_limit":1000`) {
		t.Fatalf("me = %d %s", me.Code, me.Body.String())
	}

	cross := httptest.NewRequest(http.MethodPost, "/portal/api/keys", strings.NewReader(`{"name":"x"}`))
	cross.Header.Set("Origin", "https://evil.example")
	cross.Header.Set("Content-Type", "application/json")
	cross.AddCookie(session)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, cross)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin create = %d", rec.Code)
	}

	created := do(t, h, http.MethodPost, "/portal/api/keys", `{"name":"laptop"}`, session)
	var body struct {
		Key    keyDTO `json:"key"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &body); err != nil || created.Code != http.StatusCreated || !apikey.Valid(body.Secret) || !strings.HasPrefix(body.Secret, body.Key.Prefix) {
		t.Fatalf("create = %d %s", created.Code, created.Body.String())
	}
	for _, bad := range []string{`{"name":""}`, `{"name":"a\nb"}`, `{"name":"x","extra":1}`, `nope`} {
		if rec := do(t, h, http.MethodPost, "/portal/api/keys", bad, session); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d", bad, rec.Code)
		}
	}
	do(t, h, http.MethodPost, "/portal/api/keys", `{"name":"server"}`, session)
	if rec := do(t, h, http.MethodPost, "/portal/api/keys", `{"name":"third"}`, session); rec.Code != http.StatusConflict {
		t.Fatalf("over limit = %d", rec.Code)
	}
	list := do(t, h, http.MethodGet, "/portal/api/keys", "", session)
	if list.Code != 200 || strings.Contains(list.Body.String(), body.Secret) || !strings.Contains(list.Body.String(), `"name":"laptop"`) {
		t.Fatalf("list = %s", list.Body.String())
	}
	keyPath := "/portal/api/keys/" + jsonNumber(body.Key.ID)
	if rec := do(t, h, http.MethodDelete, keyPath, "", session); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if rec := do(t, h, http.MethodDelete, keyPath, "", session); rec.Code != http.StatusNotFound {
		t.Fatalf("revoke twice = %d", rec.Code)
	}

	usage := do(t, h, http.MethodGet, "/portal/api/usage", "", session)
	var days struct {
		Items []usageDTO `json:"items"`
	}
	if err := json.Unmarshal(usage.Body.Bytes(), &days); err != nil || len(days.Items) != usageDays || days.Items[usageDays-1] != (usageDTO{Day: "2026-12-14", Count: 7}) || days.Items[0].Day != "2026-11-15" {
		t.Fatalf("usage = %s", usage.Body.String())
	}

	logout := do(t, h, http.MethodPost, "/auth/logout", "", session)
	if logout.Code != http.StatusNoContent || cookieNamed(logout, sessionCookie).MaxAge >= 0 {
		t.Fatalf("logout = %d", logout.Code)
	}
	if rec := do(t, h, http.MethodGet, "/portal/api/me", "", session); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout = %d", rec.Code)
	}
}

func TestDeleteAccount(t *testing.T) {
	store := newMemStore()
	h := newTestHandler(t, store, "")
	session := signIn(t, h)
	if rec := do(t, h, http.MethodDelete, "/portal/api/me", "", session); rec.Code != http.StatusNoContent || len(store.accounts) != 0 {
		t.Fatalf("delete = %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/portal/api/me", "", session); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me after delete = %d", rec.Code)
	}
}

func TestStaticAppFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<app-root></app-root>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main-ABC.js"), []byte("console.log(1)"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newTestHandler(t, newMemStore(), dir)
	for _, target := range []string{"/", "/dashboard", "/docs/keys"} {
		rec := do(t, h, http.MethodGet, target, "")
		if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("app-root")) || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s = %d %s", target, rec.Code, rec.Body.String())
		}
	}
	if rec := do(t, h, http.MethodGet, "/main-ABC.js", ""); rec.Code != 200 || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset = %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/missing.js", ""); rec.Code != 404 {
		t.Fatalf("missing asset = %d", rec.Code)
	}
	// The mux cleans "/../go.mod" to "/go.mod", which is not in the static directory.
	if rec := do(t, h, http.MethodGet, "/../go.mod", ""); rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "/go.mod" {
		t.Fatalf("traversal = %d %v", rec.Code, rec.Header())
	}
	if rec := do(t, h, http.MethodGet, "/go.mod", ""); rec.Code != 404 {
		t.Fatalf("outside file = %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/portal/api/nope", ""); rec.Code != 404 || !strings.Contains(rec.Body.String(), "not_found") {
		t.Fatalf("unknown api = %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/", ""); !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("csp missing")
	}
}

func jsonNumber(v int64) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
