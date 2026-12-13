package projectauth

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	_ "github.com/lib/pq"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type oauthRoundTripper func(*http.Request) (*http.Response, error)

func (f oauthRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestOAuthRoundTripIntegration(t *testing.T) {
	dsn := os.Getenv("CYAN_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	pool, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s, _ := New(pool, "test-signing-secret", time.Hour)
	ctx := context.Background()
	_, err = s.UpdateSettings(ctx, Settings{Enabled: true, AllowLogin: true, AllowRegistration: true, SessionTTLSeconds: 3600, RedirectURLs: []string{"http://localhost:3000/auth/callback"}})
	if err != nil {
		t.Fatal(err)
	}
	previous := oauthHTTP
	defer func() { oauthHTTP = previous }()
	t.Setenv("GB_PUBLIC_URL", "http://localhost:8201")
	for _, provider := range []string{"google", "github"} {
		t.Run(provider, func(t *testing.T) {
			prefix := "GB_OAUTH_" + strings.ToUpper(provider)
			t.Setenv(prefix+"_CLIENT_ID", "test-client")
			t.Setenv(prefix+"_CLIENT_SECRET", "test-secret")
			suffix := fmt.Sprint(time.Now().UnixNano())
			email := provider + suffix + "@example.com"
			frontendVerifier := strings.Repeat("a", 43)
			var authorizationChallenge string
			oauthHTTP = &http.Client{Transport: oauthRoundTripper(func(r *http.Request) (*http.Response, error) {
				body := `{}`
				switch {
				case strings.Contains(r.URL.Path, "token"):
					if err := r.ParseForm(); err != nil {
						t.Fatal(err)
					}
					if challenge(r.Form.Get("code_verifier")) != authorizationChallenge {
						t.Error("provider PKCE mismatch")
					}
					body = `{"access_token":"provider-secret","token_type":"Bearer"}`
				case strings.HasSuffix(r.URL.Path, "/emails"):
					body = `[{"email":"` + email + `","primary":true,"verified":true}]`
				case provider == "google":
					body = `{"sub":"` + suffix + `","email":"` + email + `","email_verified":true}`
				default:
					body = `{"id":` + suffix + `}`
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			start := httptest.NewRequest("GET", "/start?redirect_to="+url.QueryEscape("http://localhost:3000/auth/callback")+"&code_challenge="+challenge(frontendVerifier), nil)
			start.SetPathValue("provider", provider)
			w := httptest.NewRecorder()
			s.oauthStart(w, start)
			if w.Code != 302 {
				t.Fatalf("start %d %s", w.Code, w.Body.String())
			}
			location, _ := url.Parse(w.Header().Get("Location"))
			authorizationChallenge = location.Query().Get("code_challenge")
			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatal("missing browser binding cookie")
			}
			state := location.Query().Get("state")
			// A callback without the binding cookie cannot consume the state.
			callback := func(cookie bool) *httptest.ResponseRecorder {
				r := httptest.NewRequest("GET", "/callback?state="+url.QueryEscape(state)+"&code=fake-code", nil)
				r.SetPathValue("provider", provider)
				if cookie {
					r.AddCookie(cookies[0])
				}
				result := httptest.NewRecorder()
				s.oauthCallback(result, r)
				return result
			}
			if out := callback(false); out.Code != 401 {
				t.Fatalf("unbound callback %d", out.Code)
			}
			out := callback(true)
			if out.Code != 302 {
				t.Fatalf("callback %d %s", out.Code, out.Body.String())
			}
			redirect, _ := url.Parse(out.Header().Get("Location"))
			fragment, _ := url.ParseQuery(redirect.Fragment)
			handoff := fragment.Get("oauth_token")
			if handoff == "" {
				t.Fatal("missing handoff")
			}
			exchange := func(verifier string) *httptest.ResponseRecorder {
				raw, _ := json.Marshal(map[string]string{"token": handoff, "code_verifier": verifier})
				r := httptest.NewRequest("POST", "/exchange", strings.NewReader(string(raw)))
				w := httptest.NewRecorder()
				s.oauthExchange(w, r)
				return w
			}
			if out = exchange(strings.Repeat("b", 43)); out.Code != 401 {
				t.Fatalf("wrong app verifier %d", out.Code)
			}
			out = exchange(frontendVerifier)
			if out.Code != 200 {
				t.Fatalf("exchange %d %s", out.Code, out.Body.String())
			}
			var session struct {
				Access string `json:"access_token"`
			}
			_ = json.Unmarshal(out.Body.Bytes(), &session)
			user, err := s.Validate(ctx, session.Access)
			if err != nil || user.Email != email || !user.EmailVerified {
				t.Fatalf("invalid OAuth session: %v", err)
			}
			if out = exchange(frontendVerifier); out.Code != 401 {
				t.Fatalf("handoff replay %d", out.Code)
			}
			if out = callback(true); out.Code != 401 {
				t.Fatalf("state replay %d", out.Code)
			}
		})
	}
}
