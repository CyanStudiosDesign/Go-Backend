package projectauth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"golang.org/x/crypto/bcrypt"
)

var ErrEmailUnverified = errors.New("verify your email before signing in")

type emailJob struct{ email, purpose, redirect string }

func (s *Service) enqueueEmail(email, purpose string, redirects ...string) {
	s.emailOnce.Do(func() {
		s.emailQueue = make(chan emailJob, 64)
		go func() {
			for job := range s.emailQueue {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				if err := s.RequestEmail(ctx, job.email, job.purpose, job.redirect); err != nil {
					log.Print("Account email delivery failed; check SMTP configuration and database connectivity")
				}
				cancel()
			}
		}()
	})
	redirect := ""
	if len(redirects) > 0 {
		redirect = redirects[0]
	}
	select {
	case s.emailQueue <- emailJob{email, purpose, redirect}:
	default:
	}
}

type Mailer interface {
	Send(context.Context, string, string, string) error
}

func (s *Service) ConfigureEmail(sender Mailer, publicURL string) {
	s.mailer = sender
	s.publicURL = strings.TrimRight(publicURL, "/")
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// RequestEmail uses opaque random tokens, storing only hashes. One outstanding
// token per purpose/user is permitted. Unknown emails receive the same HTTP response.
func (s *Service) RequestEmail(ctx context.Context, email, purpose string, redirects ...string) error {
	if purpose != "reset" && purpose != "verify" && purpose != "magic" {
		return ErrInvalid
	}
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		return nil
	}
	redirect := ""
	if len(redirects) > 0 {
		redirect = redirects[0]
	}
	redirect, err = s.approvedRedirect(ctx, redirect)
	if err != nil {
		return err
	}
	if purpose == "magic" && (!settings.AllowLogin || !settings.AllowPasswordless || redirect == "") {
		return nil
	}
	email, err = normalizeEmail(email)
	if err != nil {
		return nil
	}
	if s.mailer == nil || s.publicURL == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id string
	var verified bool
	err = tx.QueryRowContext(ctx, "SELECT id,email_verified FROM auth_users WHERE email=$1 AND status='active' FOR UPDATE", email).Scan(&id, &verified)
	if errors.Is(err, sql.ErrNoRows) {
		if purpose != "magic" || !settings.AllowRegistration {
			return nil
		}
		var exists bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM auth_users WHERE email=$1)", email).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
		token, err := randomToken(32)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM auth_magic_pending WHERE expires_at<now()")
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO auth_magic_pending(token_hash,email,redirect_to,expires_at) VALUES($1,$2,$3,now()+interval '15 minutes') ON CONFLICT(email) DO UPDATE SET token_hash=excluded.token_hash,redirect_to=excluded.redirect_to,expires_at=excluded.expires_at,created_at=now() WHERE auth_magic_pending.created_at<now()-interval '1 minute'`, tokenHash(token), email, redirect)
		if err != nil {
			return err
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			return nil
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return s.mailer.Send(ctx, email, "Sign in to your account", "Open this one-time link to create your account and sign in:\n\n"+redirect+"#token="+url.QueryEscape(token)+"&type=magic")
	}
	if err != nil {
		return err
	}
	if purpose == "verify" && verified {
		return nil
	}
	var recent bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM auth_action_tokens WHERE user_id=$1 AND purpose=$2 AND created_at>now()-interval '1 minute')", id, purpose).Scan(&recent); err != nil {
		return err
	}
	if recent {
		return nil
	}
	token, err := randomToken(32)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_action_tokens WHERE user_id=$1 AND (purpose=$2 OR expires_at<now())", id, purpose); err != nil {
		return err
	}
	ttl := time.Hour
	if purpose == "magic" {
		ttl = 15 * time.Minute
	}
	if purpose == "reset" {
		ttl = 30 * time.Minute
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO auth_action_tokens(token_hash,user_id,purpose,expires_at,redirect_to) VALUES($1,$2,$3,$4,$5)", tokenHash(token), id, purpose, time.Now().Add(ttl), redirect); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	page, subject := "verify", "Verify your email"
	if purpose == "reset" {
		page, subject = "reset", "Reset your password"
	}
	link := s.publicURL + "/account/" + page + "#token=" + url.QueryEscape(token)
	if purpose == "magic" {
		subject = "Sign in to your account"
		link = redirect + "#token=" + url.QueryEscape(token) + "&type=magic"
	}
	return s.mailer.Send(ctx, email, subject, "Open this link to continue:\n\n"+link+"\n\nThis link expires and can only be used once. If you did not request it, ignore this email.")
}

func (s *Service) ConfirmEmail(ctx context.Context, token, purpose, password string) error {
	ctx = withAuthEvents(ctx)
	if len(token) < 32 || len(token) > 200 || (purpose != "reset" && purpose != "verify") {
		return ErrUnauthorized
	}
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		return ErrAuthDisabled
	}
	var hash []byte
	if purpose == "reset" {
		if err := s.checkPassword(ctx, password); err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Lock the user before touching tokens, matching RequestEmail's lock order.
	var id string
	err = tx.QueryRowContext(ctx, `SELECT u.id FROM auth_users u JOIN auth_action_tokens a ON a.user_id=u.id WHERE a.token_hash=$1 AND a.purpose=$2 AND a.expires_at>now() AND u.status='active' FOR UPDATE OF u`, tokenHash(token), purpose).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnauthorized
	}
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM auth_action_tokens WHERE token_hash=$1 AND purpose=$2 AND expires_at>now()", tokenHash(token), purpose)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrUnauthorized
	}
	operation := "password_reset"
	if purpose == "verify" {
		operation = "email_verified"
	}
	if err = beforeAuth(ctx, tx, operation, id, ""); err != nil {
		return err
	}
	if purpose == "verify" {
		_, err = tx.ExecContext(ctx, "UPDATE auth_users SET email_verified=true,updated_at=now() WHERE id=$1", id)
	} else {
		hash, err = bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE auth_users SET password_hash=$1,updated_at=now() WHERE id=$2", string(hash), id); err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE auth_sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL", id)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM auth_action_tokens WHERE user_id=$1 AND purpose IN ('reset','magic')", id)
		}
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	afterAuth(ctx, operation, id, "")
	return nil
}

func (s *Service) emailRequestHandler(purpose string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Email      string `json:"email"`
			RedirectTo string `json:"redirect_to"`
		}
		if !httpx.ReadJSON(w, r, &body) {
			return
		}
		// Delivery failures and unknown accounts have identical outward responses.
		if _, err := s.approvedRedirect(r.Context(), body.RedirectTo); err != nil {
			writeAuthError(w, err)
			return
		}
		if purpose == "magic" && body.RedirectTo == "" {
			writeAuthError(w, ErrInvalid)
			return
		}
		s.enqueueEmail(body.Email, purpose, body.RedirectTo)
		httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"message": "If the account is eligible, an email will be sent."})
	}
}

func (s *Service) emailConfirmHandler(purpose string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Token    string `json:"token"`
			Password string `json:"new_password"`
		}
		if !httpx.ReadJSON(w, r, &body) {
			return
		}
		var redirect string
		_ = s.db.QueryRowContext(r.Context(), "SELECT redirect_to FROM auth_action_tokens WHERE token_hash=$1 AND purpose=$2", tokenHash(body.Token), purpose).Scan(&redirect)
		redirect, err := s.approvedRedirect(r.Context(), redirect)
		if err != nil {
			writeAuthError(w, err)
			return
		}
		if err := s.ConfirmEmail(r.Context(), body.Token, purpose, body.Password); err != nil {
			writeAuthError(w, err)
			return
		}
		httpx.WriteJSON(w, 200, map[string]string{"message": fmt.Sprintf("%s completed", purpose), "redirect_to": redirect})
	}
}
