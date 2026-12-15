// Package projectscripts executes trusted project extensions, not untrusted tenants.
package projectscripts

import (
	"context"
	"database/sql"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"net/http"
)

const APIVersion = 1
const MaxBundleBytes = 2 << 20

type Response struct {
	Status  int               `json:"status"`
	Body    any               `json:"body"`
	Headers map[string]string `json:"headers,omitempty"`
}
type Session interface {
	Call(context.Context, bool, string, []any) (any, error)
	Finish(bool) ([]hooks.Event, error)
}
type Host interface {
	Begin(context.Context, *sql.Tx, *http.Request) (Session, error)
	Authorize(*http.Request, string) (*http.Request, map[string]any, error)
}
type Manifest struct {
	APIVersion int     `json:"apiVersion"`
	Build      string  `json:"build"`
	Entries    []Entry `json:"entries"`
}
type Entry struct {
	Kind   string `json:"kind"`
	File   string `json:"file"`
	Hash   string `json:"sha256"`
	Source string `json:"source"`
}
