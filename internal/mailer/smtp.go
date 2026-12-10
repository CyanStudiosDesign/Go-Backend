package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"
)

type SMTP struct {
	host, port, user, password, from string
	insecure                         bool
}

func FromEnv() (*SMTP, string, error) {
	host := os.Getenv("GB_SMTP_HOST")
	if host == "" {
		return nil, "", nil
	}
	from, err := mail.ParseAddress(os.Getenv("GB_SMTP_FROM"))
	if err != nil {
		return nil, "", fmt.Errorf("GB_SMTP_FROM must be a valid address")
	}
	public := strings.TrimRight(os.Getenv("GB_PUBLIC_URL"), "/")
	parsed, err := url.Parse(public)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Fragment != "" || parsed.RawQuery != "" || parsed.User != nil {
		return nil, "", fmt.Errorf("GB_PUBLIC_URL must be an absolute http(s) URL without credentials, query, or fragment")
	}
	port := os.Getenv("GB_SMTP_PORT")
	if port == "" {
		port = "587"
	}
	return &SMTP{host: host, port: port, user: os.Getenv("GB_SMTP_USER"), password: os.Getenv("GB_SMTP_PASSWORD"), from: from.Address, insecure: os.Getenv("GB_SMTP_ALLOW_INSECURE") == "true"}, public, nil
}

func (s *SMTP) Send(ctx context.Context, to, subject, body string) error {
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(s.host, s.port))
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	if s.port == "465" {
		secure := tls.Client(conn, &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12})
		if err := secure.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return err
	}
	defer client.Close()
	if _, alreadySecure := client.TLSConnectionState(); alreadySecure {
		// Implicit TLS connection (port 465).
	} else if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	} else if !s.insecure {
		return fmt.Errorf("SMTP server must support STARTTLS")
	}
	if s.user != "" {
		if err := client.Auth(smtp.PlainAuth("", s.user, s.password, s.host)); err != nil {
			return err
		}
	}
	if err := client.Mail(s.from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	output, err := client.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", s.from, to, subject, strings.ReplaceAll(body, "\n", "\r\n"))
	if err != nil {
		output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	return client.Quit()
}
