package projectauth

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/authhooks"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"time"
)

type authEventsKey struct{}

func withAuthEvents(ctx context.Context) context.Context {
	if ctx.Value(authEventsKey{}) != nil {
		return ctx
	}
	events := []hooks.Event{}
	return context.WithValue(ctx, authEventsKey{}, &events)
}
func beforeAuth(ctx context.Context, tx *sql.Tx, operation, id, email string) error {
	if err := authhooks.RunBefore(ctx, tx, authhooks.Event{Operation: operation, UserID: id, Email: email, Children: authChildren(ctx)}); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}
func afterAuth(source context.Context, operation, id, email string) {
	if events := authChildren(source); events != nil {
		committed := append([]hooks.Event{}, (*events)...)
		*events = nil
		db.AfterCommit(committed)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(source), 5*time.Second)
	defer cancel()
	authhooks.RunAfter(ctx, authhooks.Event{Operation: operation, UserID: id, Email: email})
}

func authChildren(ctx context.Context) *[]hooks.Event {
	events, _ := ctx.Value(authEventsKey{}).(*[]hooks.Event)
	return events
}
