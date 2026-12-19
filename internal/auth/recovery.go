package auth

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"

	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

var adminDomain = regexp.MustCompile(`(?i)^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$`)

func NormalizeAdminEmail(value string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(value))
	parsed, err := mail.ParseAddress(email)
	_, domain, _ := strings.Cut(email, "@")
	if err != nil || parsed.Name != "" || parsed.Address != email ||
		strings.Count(email, "@") != 1 || len(email) > 254 || !adminDomain.MatchString(domain) {
		return "", errors.New("enter a single valid admin email address")
	}
	return email, nil
}

func hashAdminPassword(password string) ([]byte, error) {
	if len(password) < 8 || len(password) > 72 {
		return nil, errors.New("admin password must be 8–72 bytes")
	}
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

func explainAdminWrite(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return errors.New("an admin already uses that email")
	}
	return err
}

func (s *Service) ListAdmins(ctx context.Context) ([]Admin, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, email FROM admin_users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	admins := []Admin{}
	for rows.Next() {
		var admin Admin
		if err = rows.Scan(&admin.ID, &admin.Email); err != nil {
			return nil, err
		}
		admins = append(admins, admin)
	}
	return admins, rows.Err()
}

func (s *Service) RecoverAdmin(ctx context.Context, id int, action, value string) (Admin, error) {
	var admin Admin
	var statement string
	var err error
	switch action {
	case "set-email":
		value, err = NormalizeAdminEmail(value)
		statement = "UPDATE admin_users SET email=$2 WHERE id=$1 RETURNING id,email"
	case "reset-password":
		var hash []byte
		hash, err = hashAdminPassword(value)
		value = string(hash)
		statement = "UPDATE admin_users SET password_hash=$2 WHERE id=$1 RETURNING id,email"
	default:
		return admin, errors.New("unknown admin recovery action")
	}
	if err != nil {
		return admin, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return admin, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, statement, id, value).Scan(&admin.ID, &admin.Email); err != nil {
		return admin, fmt.Errorf("update admin %d: %w", id, explainAdminWrite(err))
	}
	if action == "reset-password" {
		if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE admin_id=$1", id); err != nil {
			return admin, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO cyan_audit
		(table_name, record_id, operation, actor) VALUES ('admin_users',$1,$2,'host:cli')`, id, action); err != nil {
		return admin, err
	}
	return admin, tx.Commit()
}
