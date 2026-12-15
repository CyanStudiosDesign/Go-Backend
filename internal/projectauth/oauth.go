package projectauth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type oauthProvider struct{ ID, Secret, Authorize, Token, UserInfo, Scope string }

func providerConfig(name string) (oauthProvider, error) {
	var p oauthProvider
	switch name {
	case "google":
		p = oauthProvider{Authorize: "https://accounts.google.com/o/oauth2/v2/auth", Token: "https://oauth2.googleapis.com/token", UserInfo: "https://openidconnect.googleapis.com/v1/userinfo", Scope: "openid email profile"}
	case "github":
		p = oauthProvider{Authorize: "https://github.com/login/oauth/authorize", Token: "https://github.com/login/oauth/access_token", UserInfo: "https://api.github.com/user", Scope: "read:user user:email"}
	default:
		return p, ErrInvalid
	}
	prefix := "GB_OAUTH_" + strings.ToUpper(name)
	p.ID = os.Getenv(prefix + "_CLIENT_ID")
	p.Secret = os.Getenv(prefix + "_CLIENT_SECRET")
	if p.ID == "" || p.Secret == "" {
		return p, ErrAuthDisabled
	}
	return p, nil
}
func oauthBase() (string, error) {
	base := strings.TrimRight(os.Getenv("GB_PUBLIC_URL"), "/")
	u, err := url.Parse(base)
	if err != nil || !validRedirect(base) || u.RawQuery != "" {
		return "", fmt.Errorf("%w: configure GB_PUBLIC_URL for OAuth", ErrInvalid)
	}
	return base, nil
}
func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

var challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func (s *Service) oauthStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("provider")
	p, err := providerConfig(name)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	settings, err := s.GetSettings(r.Context())
	if err != nil || !settings.Enabled || !settings.AllowLogin {
		writeAuthError(w, ErrAuthDisabled)
		return
	}
	redirect, err := s.approvedRedirect(r.Context(), r.URL.Query().Get("redirect_to"))
	if err != nil || redirect == "" {
		writeAuthError(w, ErrInvalid)
		return
	}
	handoff := r.URL.Query().Get("code_challenge")
	if !challengePattern.MatchString(handoff) {
		writeAuthError(w, ErrInvalid)
		return
	}
	base, err := oauthBase()
	if err != nil {
		writeAuthError(w, err)
		return
	}
	state, err := randomToken(32)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	binding, err := randomToken(32)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	verifier, err := randomToken(32)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	_, err = s.db.ExecContext(r.Context(), "DELETE FROM auth_oauth_states WHERE expires_at<now(); DELETE FROM auth_handoffs WHERE expires_at<now()")
	if err != nil {
		writeAuthError(w, err)
		return
	}
	_, err = s.db.ExecContext(r.Context(), "INSERT INTO auth_oauth_states(token_hash,browser_hash,provider,verifier,handoff_challenge,redirect_to,expires_at) VALUES($1,$2,$3,$4,$5,$6,now()+interval '10 minutes')", tokenHash(state), tokenHash(binding), name, verifier, handoff, redirect)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	callback := "/api/auth/oauth/" + name + "/callback"
	http.SetCookie(w, &http.Cookie{Name: "cyan_oauth_" + name, Value: binding, Path: callback, HttpOnly: true, Secure: strings.HasPrefix(base, "https:"), SameSite: http.SameSiteLaxMode, MaxAge: 600})
	q := url.Values{"client_id": {p.ID}, "response_type": {"code"}, "redirect_uri": {base + callback}, "scope": {p.Scope}, "state": {state}, "code_challenge": {challenge(verifier)}, "code_challenge_method": {"S256"}}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, p.Authorize+"?"+q.Encode(), 302)
}

var oauthHTTP = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func oauthJSON(ctx context.Context, method, endpoint, token string, form url.Values, destination any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Cyan-Backend")
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := oauthHTTP.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return errors.New("OAuth provider rejected request")
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	decoder.UseNumber()
	return decoder.Decode(destination)
}
func oauthIdentity(ctx context.Context, name string, p oauthProvider, access string) (string, string, error) {
	var info map[string]any
	if err := oauthJSON(ctx, "GET", p.UserInfo, access, nil, &info); err != nil {
		return "", "", err
	}
	email, _ := info["email"].(string)
	subject, _ := info["sub"].(string)
	if name == "google" {
		verified, _ := info["email_verified"].(bool)
		if !verified || subject == "" {
			return "", "", ErrUnauthorized
		}
	} else {
		n, ok := info["id"].(json.Number)
		if !ok {
			return "", "", ErrUnauthorized
		}
		subject = n.String()
		var emails []struct {
			Email    string `json:"email"`
			Primary  bool   `json:"primary"`
			Verified bool   `json:"verified"`
		}
		if err := oauthJSON(ctx, "GET", "https://api.github.com/user/emails", access, nil, &emails); err != nil {
			return "", "", err
		}
		email = ""
		for _, item := range emails {
			if item.Primary && item.Verified {
				email = item.Email
				break
			}
		}
	}
	email, err := normalizeEmail(email)
	return subject, email, err
}
func (s *Service) oauthCallback(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(withAuthEvents(r.Context()))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	name := r.PathValue("provider")
	p, err := providerConfig(name)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	base, err := oauthBase()
	if err != nil {
		writeAuthError(w, err)
		return
	}
	cookie, err := r.Cookie("cyan_oauth_" + name)
	if err != nil {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	callback := "/api/auth/oauth/" + name + "/callback"
	http.SetCookie(w, &http.Cookie{Name: cookie.Name, Path: callback, MaxAge: -1, HttpOnly: true, Secure: strings.HasPrefix(base, "https:"), SameSite: http.SameSiteLaxMode})
	if r.URL.Query().Get("error") != "" {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	code, state := r.URL.Query().Get("code"), r.URL.Query().Get("state")
	if len(code) < 1 || len(code) > 4096 || len(state) > 200 {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	var verifier, redirect, handoffChallenge string
	err = s.db.QueryRowContext(r.Context(), "DELETE FROM auth_oauth_states WHERE token_hash=$1 AND browser_hash=$2 AND provider=$3 AND expires_at>now() RETURNING verifier,redirect_to,handoff_challenge", tokenHash(state), tokenHash(cookie.Value), name).Scan(&verifier, &redirect, &handoffChallenge)
	if err != nil {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	redirect, err = s.approvedRedirect(r.Context(), redirect)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	var token struct {
		Access string `json:"access_token"`
		Type   string `json:"token_type"`
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	err = oauthJSON(ctx, "POST", p.Token, "", url.Values{"client_id": {p.ID}, "client_secret": {p.Secret}, "code": {code}, "grant_type": {"authorization_code"}, "redirect_uri": {base + callback}, "code_verifier": {verifier}}, &token)
	if err != nil || token.Access == "" || !strings.EqualFold(token.Type, "bearer") {
		httpx.WriteError(w, 401, "OAuth code exchange failed")
		return
	}
	subject, email, err := oauthIdentity(ctx, name, p, token.Access)
	if err != nil {
		httpx.WriteError(w, 401, "OAuth requires a verified provider email")
		return
	}
	settings, err := s.GetSettings(ctx)
	if err != nil || !settings.Enabled || !settings.AllowLogin {
		writeAuthError(w, ErrAuthDisabled)
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	defer tx.Rollback()
	var id, status string
	created := false
	err = tx.QueryRowContext(ctx, "SELECT u.id,u.status FROM auth_identities i JOIN auth_users u ON u.id=i.user_id WHERE i.provider=$1 AND i.subject=$2 FOR UPDATE OF u", name, subject).Scan(&id, &status)
	if errors.Is(err, sql.ErrNoRows) {
		if !settings.AllowRegistration {
			writeAuthError(w, ErrRegistrationDisabled)
			return
		}
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM auth_users WHERE email=$1)", email).Scan(&exists); err != nil {
			writeAuthError(w, err)
			return
		}
		if exists {
			httpx.WriteError(w, 409, "An account already uses this email. Sign in with its existing method; automatic identity linking is disabled.")
			return
		}
		id, err = randomUUID()
		if err == nil {
			err = beforeAuth(ctx, tx, "signup", id, email)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO auth_users(id,email,password_hash,email_verified) VALUES($1,$2,'!oauth',true)", id, email)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO auth_identities(provider,subject,user_id) VALUES($1,$2,$3)", name, subject, id)
		}
		status = StatusActive
		created = err == nil
	}
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if status != StatusActive {
		writeAuthError(w, ErrUserDisabled)
		return
	}
	handoff, err := randomToken(32)
	if err == nil {
		_, err = tx.ExecContext(ctx, "INSERT INTO auth_handoffs(token_hash,user_id,challenge,redirect_to,expires_at) VALUES($1,$2,$3,$4,now()+interval '90 seconds')", tokenHash(handoff), id, handoffChallenge, redirect)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		writeAuthError(w, err)
		return
	}
	if created {
		afterAuth(r.Context(), "signup", id, email)
	}
	http.Redirect(w, r, redirect+"#oauth_token="+url.QueryEscape(handoff), 302)
}
func (s *Service) oauthExchange(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token    string `json:"token"`
		Verifier string `json:"code_verifier"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	if len(body.Verifier) < 43 || len(body.Verifier) > 128 || len(body.Token) > 200 {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	settings, err := s.GetSettings(r.Context())
	if err != nil || !settings.Enabled || !settings.AllowLogin {
		writeAuthError(w, ErrAuthDisabled)
		return
	}
	var id, redirect string
	err = s.db.QueryRowContext(r.Context(), "DELETE FROM auth_handoffs WHERE token_hash=$1 AND challenge=$2 AND expires_at>now() RETURNING user_id,redirect_to", tokenHash(body.Token), challenge(body.Verifier)).Scan(&id, &redirect)
	if err != nil {
		writeAuthError(w, ErrUnauthorized)
		return
	}
	if _, err = s.approvedRedirect(r.Context(), redirect); err != nil {
		writeAuthError(w, err)
		return
	}
	user, err := s.GetUser(r.Context(), id)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	access, expiry, user, err := s.newSession(r.Context(), *user, settings)
	if err != nil {
		writeAuthError(w, err)
		return
	}
	refresh, refreshExpiry, err := s.issueRefresh(r.Context(), access)
	if err != nil {
		_ = s.Logout(r.Context(), access)
		writeAuthError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 200, map[string]any{"access_token": access, "refresh_token": refresh, "refresh_expires_at": refreshExpiry, "expires_at": expiry, "token_type": "bearer", "user": user, "redirect_to": redirect})
}
func (s *Service) OAuthRoutes(mux *http.ServeMux) {
	for _, provider := range []string{"google", "github"} {
		mux.HandleFunc("GET /api/auth/oauth/"+provider+"/start", func(w http.ResponseWriter, r *http.Request) { r.SetPathValue("provider", provider); s.oauthStart(w, r) })
		mux.HandleFunc("GET /api/auth/oauth/"+provider+"/callback", func(w http.ResponseWriter, r *http.Request) {
			r.SetPathValue("provider", provider)
			s.oauthCallback(w, r)
		})
	}
	mux.HandleFunc("POST /api/auth/oauth/exchange", s.oauthExchange)
	mux.HandleFunc("GET /api/auth/providers", func(w http.ResponseWriter, r *http.Request) {
		names := []string{}
		for _, name := range []string{"google", "github"} {
			if _, err := providerConfig(name); err == nil {
				names = append(names, name)
			}
		}
		httpx.WriteJSON(w, 200, map[string]any{"oauth": names})
	})
}
