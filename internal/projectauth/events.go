package projectauth

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/authhooks"
	"time"
)

func beforeAuth(ctx context.Context, tx *sql.Tx, operation, id, email string) error {
	if err := authhooks.RunBefore(ctx, tx, authhooks.Event{Operation: operation, UserID: id, Email: email}); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}
func afterAuth(operation, id, email string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	authhooks.RunAfter(ctx, authhooks.Event{Operation: operation, UserID: id, Email: email})
}
