package projectauth

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

type PasswordPolicy struct {
	MinLength int  `json:"min_length"`
	MaxLength int  `json:"max_length"`
	Uppercase bool `json:"require_uppercase"`
	Lowercase bool `json:"require_lowercase"`
	Digit     bool `json:"require_digit"`
	Symbol    bool `json:"require_symbol"`
}

func (p *PasswordPolicy) defaults() {
	if p.MinLength == 0 {
		p.MinLength = 8
	}
	if p.MaxLength == 0 {
		p.MaxLength = 72
	}
}
func (p PasswordPolicy) valid() bool {
	p.defaults()
	return p.MinLength >= 8 && p.MaxLength <= 72 && p.MinLength <= p.MaxLength
}
func (p PasswordPolicy) Check(password string) error {
	p.defaults()
	if !p.valid() || len(password) < p.MinLength || len(password) > p.MaxLength {
		return fmt.Errorf("%w: password must be %d–%d bytes", ErrInvalid, p.MinLength, p.MaxLength)
	}
	upper, lower, digit, symbol := false, false, false, false
	for _, c := range password {
		upper = upper || unicode.IsUpper(c)
		lower = lower || unicode.IsLower(c)
		digit = digit || unicode.IsDigit(c)
		symbol = symbol || (!unicode.IsLetter(c) && !unicode.IsDigit(c) && !unicode.IsSpace(c))
	}
	if p.Uppercase && !upper || p.Lowercase && !lower || p.Digit && !digit || p.Symbol && !symbol {
		return fmt.Errorf("%w: password does not meet the configured character requirements", ErrInvalid)
	}
	return nil
}
func (p *PasswordPolicy) Scan(value any) error {
	var b []byte
	switch v := value.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return fmt.Errorf("invalid password policy")
	}
	if err := json.Unmarshal(b, p); err != nil {
		return err
	}
	p.defaults()
	return nil
}
func (p PasswordPolicy) Value() (driver.Value, error) {
	p.defaults()
	b, err := json.Marshal(p)
	return string(b), err
}
func (s *Service) checkPassword(ctx context.Context, password string) error {
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return err
	}
	return settings.PasswordPolicy.Check(password)
}
func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.ContainsAny(raw, "\r\n\\") || strings.Contains(raw, "*") {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
}
func (s *Service) approvedRedirect(ctx context.Context, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return "", err
	}
	if !validRedirect(raw) {
		return "", fmt.Errorf("%w: invalid authentication redirect", ErrInvalid)
	}
	for _, allowed := range settings.RedirectURLs {
		if raw == allowed {
			return raw, nil
		}
	}
	return "", fmt.Errorf("%w: authentication redirect is not approved", ErrInvalid)
}
