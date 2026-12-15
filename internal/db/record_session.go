package db

import (
	"context"
	"database/sql"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
)

// RecordSession lets trusted in-process extensions share the original transaction.
// Its owner commits and dispatches Events; nested reads must never commit it.
type RecordSession struct {
	Tx     *sql.Tx
	Events *[]hooks.Event
}
type recordSessionKey struct{}

func WithRecordSession(ctx context.Context, session *RecordSession) context.Context {
	return context.WithValue(ctx, recordSessionKey{}, session)
}
func CurrentRecordSession(ctx context.Context) *RecordSession {
	s, _ := ctx.Value(recordSessionKey{}).(*RecordSession)
	return s
}
