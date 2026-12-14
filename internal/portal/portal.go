// Package portal serves the developer portal: GitHub sign-in, API key
// management, usage, and the static web app. It never calls the data sources.
package portal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/czarist/api_brasileirao/internal/apikey"
	"github.com/czarist/api_brasileirao/internal/domain"
)

const (
	sessionCookie = "portal_session"
	stateCookie   = "portal_oauth_state"
	usageDays     = 30
)

// Store persists accounts, keys, sessions, and usage.
type Store interface {
	UpsertGitHubAccount(ctx context.Context, githubID int64, login string) (domain.Account, error)
	CreateSession(ctx context.Context, tokenHash []byte, accountID int64, expires time.Time) error
	SessionAccount(ctx context.Context, tokenHash []byte) (domain.Account, error)
	DeleteSession(ctx context.Context, tokenHash []byte) error
	ListKeys(ctx context.Context, accountID int64) ([]domain.APIKey, error)
	CreateKey(ctx context.Context, accountID int64, name, display string, keyHash []byte, maxActive int) (domain.APIKey, error)
	RevokeKey(ctx context.Context, accountID, keyID int64) error
	Usage(ctx context.Context, accountID int64, since time.Time) ([]domain.UsageDay, error)
	DeleteAccount(ctx context.Context, accountID int64) error
}

// Options configures the portal.
type Options struct {
	PublicURL      string
	APIURL         string
	ClientID       string
	ClientSecret   string
	CookieSecure   bool
	SessionTTL     time.Duration
	MaxKeys        int
	KeyDailyLimit  int
	AnonDailyLimit int
	StaticDir      string
	GitHubWebURL   string
	GitHubAPIURL   string
	HTTPClient     *http.Client
	Log            *slog.Logger
	Now            func() time.Time
}

// Handler is the portal HTTP server.
type Handler struct {
	store  Store
	opts   Options
	mux    *http.ServeMux
	static fs.FS
}

// New registers the portal routes.
func New(store Store, opts Options) *Handler {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.GitHubWebURL == "" {
		opts.GitHubWebURL = "https://github.com"
	}
	if opts.GitHubAPIURL == "" {
		opts.GitHubAPIURL = "https://api.github.com"
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	if opts.SessionTTL <= 0 {
		opts.SessionTTL = 30 * 24 * time.Hour
	}
	if opts.MaxKeys < 1 {
		opts.MaxKeys = 3
	}
	h := &Handler{store: store, opts: opts, mux: http.NewServeMux()}
	if opts.StaticDir != "" {
		h.static = os.DirFS(opts.StaticDir)
	}
	h.mux.HandleFunc("GET /health/live", h.live)
	h.mux.HandleFunc("GET /auth/github/login", h.login)
	h.mux.HandleFunc("GET /auth/github/callback", h.callback)
	h.mux.HandleFunc("POST /auth/logout", h.logout)
	h.mux.HandleFunc("GET /portal/api/config", h.config)
	h.mux.HandleFunc("GET /portal/api/me", h.withAccount(h.me))
	h.mux.HandleFunc("DELETE /portal/api/me", h.withAccount(h.deleteAccount))
	h.mux.HandleFunc("GET /portal/api/keys", h.withAccount(h.listKeys))
	h.mux.HandleFunc("POST /portal/api/keys", h.withAccount(h.createKey))
	h.mux.HandleFunc("DELETE /portal/api/keys/{id}", h.withAccount(h.revokeKey))
	h.mux.HandleFunc("GET /portal/api/usage", h.withAccount(h.usage))
	h.mux.HandleFunc("GET /", h.serveStatic)
	return h
}

// ServeHTTP adds security headers and rejects cross-site writes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "same-origin")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https://avatars.githubusercontent.com; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != h.opts.PublicURL {
		writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request refused")
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			h.opts.Log.Error("portal panic", "panic", recovered, "path", r.URL.Path)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
		}
	}()
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) live(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type configDTO struct {
	APIURL         string `json:"api_url"`
	KeyDailyLimit  int    `json:"key_daily_limit"`
	AnonDailyLimit int    `json:"anon_daily_limit"`
	MaxKeys        int    `json:"max_keys"`
}

func (h *Handler) config(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, configDTO{
		APIURL:         h.opts.APIURL,
		KeyDailyLimit:  h.opts.KeyDailyLimit,
		AnonDailyLimit: h.opts.AnonDailyLimit,
		MaxKeys:        h.opts.MaxKeys,
	})
}

// withAccount resolves the session cookie or answers 401.
func (h *Handler) withAccount(next func(http.ResponseWriter, *http.Request, domain.Account)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || !validHex(cookie.Value, 64) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in first")
			return
		}
		account, err := h.store.SessionAccount(r.Context(), tokenHash(cookie.Value))
		if errors.Is(err, domain.ErrNotFound) {
			h.clearCookie(w, sessionCookie, "/")
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in first")
			return
		}
		if err != nil {
			h.storeError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r, account)
	}
}

type meDTO struct {
	Login      string    `json:"login"`
	AvatarURL  string    `json:"avatar_url"`
	DailyLimit int       `json:"daily_limit"`
	UsedToday  int       `json:"used_today"`
	ResetAt    time.Time `json:"reset_at"`
	MaxKeys    int       `json:"max_keys"`
	APIURL     string    `json:"api_url"`
	CreatedAt  time.Time `json:"created_at"`
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request, account domain.Account) {
	now := h.opts.Now().UTC()
	today := now.Truncate(24 * time.Hour)
	days, err := h.store.Usage(r.Context(), account.ID, today)
	if err != nil {
		h.storeError(w, err)
		return
	}
	used := 0
	for _, day := range days {
		if day.Day.Format(time.DateOnly) == today.Format(time.DateOnly) {
			used = day.Count
		}
	}
	limit := h.opts.KeyDailyLimit
	if account.DailyLimit != nil {
		limit = *account.DailyLimit
	}
	writeJSON(w, http.StatusOK, meDTO{
		Login:      account.GitHubLogin,
		AvatarURL:  "https://avatars.githubusercontent.com/u/" + strconv.FormatInt(account.GitHubID, 10) + "?s=80",
		DailyLimit: limit,
		UsedToday:  used,
		ResetAt:    today.Add(24 * time.Hour),
		MaxKeys:    h.opts.MaxKeys,
		APIURL:     h.opts.APIURL,
		CreatedAt:  account.CreatedAt.UTC(),
	})
}

func (h *Handler) deleteAccount(w http.ResponseWriter, r *http.Request, account domain.Account) {
	if err := h.store.DeleteAccount(r.Context(), account.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
		h.storeError(w, err)
		return
	}
	h.clearCookie(w, sessionCookie, "/")
	w.WriteHeader(http.StatusNoContent)
}

type keyDTO struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

func toKeyDTO(key domain.APIKey) keyDTO {
	return keyDTO{ID: key.ID, Name: key.Name, Prefix: key.Display, CreatedAt: key.CreatedAt.UTC(), LastUsedAt: utcPtr(key.LastUsedAt), RevokedAt: utcPtr(key.RevokedAt)}
}

func (h *Handler) listKeys(w http.ResponseWriter, r *http.Request, account domain.Account) {
	keys, err := h.store.ListKeys(r.Context(), account.ID)
	if err != nil {
		h.storeError(w, err)
		return
	}
	items := make([]keyDTO, 0, len(keys))
	for _, key := range keys {
		items = append(items, toKeyDTO(key))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) createKey(w http.ResponseWriter, r *http.Request, account domain.Account) {
	var body struct {
		Name string `json:"name"`
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, http.StatusUnsupportedMediaType, "invalid", "send application/json")
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "invalid JSON body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		writeError(w, http.StatusBadRequest, "invalid", "name must have 1 to 60 printable characters")
		return
	}
	key, err := apikey.New()
	if err != nil {
		h.opts.Log.Error("generate key", "error", err.Error())
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	stored, err := h.store.CreateKey(r.Context(), account.ID, name, key.Display, key.Hash, h.opts.MaxKeys)
	if errors.Is(err, domain.ErrKeyLimit) {
		writeError(w, http.StatusConflict, "key_limit", "revoke a key before creating another")
		return
	}
	if err != nil {
		h.storeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"key": toKeyDTO(stored), "secret": key.Plain})
}

func (h *Handler) revokeKey(w http.ResponseWriter, r *http.Request, account domain.Account) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid", "invalid key id")
		return
	}
	if err := h.store.RevokeKey(r.Context(), account.ID, id); errors.Is(err, domain.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "key not found")
		return
	} else if err != nil {
		h.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type usageDTO struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

// usage returns the last 30 UTC days, oldest first, with zero days filled in.
func (h *Handler) usage(w http.ResponseWriter, r *http.Request, account domain.Account) {
	today := h.opts.Now().UTC().Truncate(24 * time.Hour)
	since := today.AddDate(0, 0, -(usageDays - 1))
	days, err := h.store.Usage(r.Context(), account.ID, since)
	if err != nil {
		h.storeError(w, err)
		return
	}
	counts := make(map[string]int, len(days))
	for _, day := range days {
		counts[day.Day.Format(time.DateOnly)] = day.Count
	}
	items := make([]usageDTO, 0, usageDays)
	for d := since; !d.After(today); d = d.AddDate(0, 0, 1) {
		key := d.Format(time.DateOnly)
		items = append(items, usageDTO{Day: key, Count: counts[key]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// serveStatic serves the built web app. Unknown paths without an extension get
// index.html so client-side routes survive a reload.
func (h *Handler) serveStatic(w http.ResponseWriter, r *http.Request) {
	if h.static == nil || strings.HasPrefix(r.URL.Path, "/portal/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
		writeError(w, http.StatusNotFound, "not_found", "route not found")
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if info, err := fs.Stat(h.static, name); err != nil || info.IsDir() {
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
	}
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeFileFS(w, r, h.static, name)
}

func (h *Handler) storeError(w http.ResponseWriter, err error) {
	h.opts.Log.Error("portal store", "error", err.Error())
	writeError(w, http.StatusServiceUnavailable, "unavailable", "database is unavailable")
}

func (h *Handler) setCookie(w http.ResponseWriter, name, value, cookiePath string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     cookiePath,
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   h.opts.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearCookie(w http.ResponseWriter, name, cookiePath string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: cookiePath, MaxAge: -1, HttpOnly: true, Secure: h.opts.CookieSecure, SameSite: http.SameSiteLaxMode})
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func validHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}
