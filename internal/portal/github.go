package portal

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/czarist/api_brasileirao/internal/domain"
)

const githubBodyLimit = 1 << 20

// login sends the browser to GitHub with a one-time state bound to a cookie.
func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	state, err := randomHex(32)
	if err != nil {
		h.opts.Log.Error("oauth state", "error", err.Error())
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	h.setCookie(w, stateCookie, state, "/auth/github", 10*time.Minute)
	query := url.Values{
		"client_id":    {h.opts.ClientID},
		"redirect_uri": {h.callbackURL()},
		"state":        {state},
		"allow_signup": {"true"},
	}
	http.Redirect(w, r, h.opts.GitHubWebURL+"/login/oauth/authorize?"+query.Encode(), http.StatusFound)
}

// callback finishes the OAuth flow, creates the account, and starts a session.
// The GitHub access token is used once and never stored.
func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	fail := func(reason string, err error) {
		attrs := []any{"reason", reason}
		if err != nil {
			attrs = append(attrs, "error", err.Error())
		}
		h.opts.Log.Warn("github sign-in failed", attrs...)
		http.Redirect(w, r, h.opts.PublicURL+"/?login=failed", http.StatusFound)
	}
	cookie, err := r.Cookie(stateCookie)
	h.clearCookie(w, stateCookie, "/auth/github")
	state := r.URL.Query().Get("state")
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		fail("state mismatch", nil)
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" || len(code) > 256 {
		fail("missing code", nil)
		return
	}
	token, err := h.exchangeCode(r.Context(), code)
	if err != nil {
		fail("token exchange", err)
		return
	}
	user, err := h.githubUser(r.Context(), token)
	if err != nil {
		fail("user lookup", err)
		return
	}
	account, err := h.store.UpsertGitHubAccount(r.Context(), user.ID, user.Login)
	if err != nil {
		reason := "store"
		if errors.Is(err, domain.ErrNotFound) {
			reason = "account disabled"
			err = nil
		}
		fail(reason, err)
		return
	}
	session, err := randomHex(32)
	if err != nil {
		fail("session token", err)
		return
	}
	if err := h.store.CreateSession(r.Context(), tokenHash(session), account.ID, h.opts.Now().Add(h.opts.SessionTTL)); err != nil {
		fail("session store", err)
		return
	}
	h.setCookie(w, sessionCookie, session, "/", h.opts.SessionTTL)
	http.Redirect(w, r, h.opts.PublicURL+"/dashboard", http.StatusFound)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil && validHex(cookie.Value, 64) {
		if err := h.store.DeleteSession(r.Context(), tokenHash(cookie.Value)); err != nil {
			h.storeError(w, err)
			return
		}
	}
	h.clearCookie(w, sessionCookie, "/")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) callbackURL() string {
	return h.opts.PublicURL + "/auth/github/callback"
}

func (h *Handler) exchangeCode(ctx context.Context, code string) (string, error) {
	form := url.Values{
		"client_id":     {h.opts.ClientID},
		"client_secret": {h.opts.ClientSecret},
		"code":          {code},
		"redirect_uri":  {h.callbackURL()},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.opts.GitHubWebURL+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	var body struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := h.githubJSON(req, &body); err != nil {
		return "", err
	}
	if body.Error != "" || body.AccessToken == "" {
		return "", fmt.Errorf("github token error %q", body.Error)
	}
	return body.AccessToken, nil
}

type githubUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

func (h *Handler) githubUser(ctx context.Context, token string) (githubUser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.opts.GitHubAPIURL+"/user", nil)
	if err != nil {
		return githubUser{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	var user githubUser
	if err := h.githubJSON(req, &user); err != nil {
		return githubUser{}, err
	}
	if user.ID < 1 || user.Login == "" || len(user.Login) > 39 {
		return githubUser{}, fmt.Errorf("github user is incomplete")
	}
	return user, nil
}

func (h *Handler) githubJSON(req *http.Request, out any) error {
	req.Header.Set("User-Agent", "api-brasileirao-portal")
	res, err := h.opts.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("github request: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("github status %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, githubBodyLimit)).Decode(out); err != nil {
		return fmt.Errorf("decode github response: %w", err)
	}
	return nil
}
