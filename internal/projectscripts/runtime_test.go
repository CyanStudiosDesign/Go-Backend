package projectscripts

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/hooks"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeHost struct {
	mu                sync.Mutex
	committed, rolled int
	auth              string
}
type fakeSession struct{ h *fakeHost }

func (h *fakeHost) Begin(context.Context, *sql.Tx, *http.Request) (Session, error) {
	return &fakeSession{h}, nil
}
func (h *fakeHost) Authorize(r *http.Request, mode string) (*http.Request, map[string]any, error) {
	h.auth = mode
	return r, nil, nil
}
func (s *fakeSession) Call(ctx context.Context, system bool, method string, args []any) (any, error) {
	switch method {
	case "user":
		return nil, nil
	case "records.list":
		return []map[string]any{{"id": 1}}, nil
	default:
		return nil, nil
	}
}
func (s *fakeSession) Finish(success bool) ([]hooks.Event, error) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	if success {
		s.h.committed++
	} else {
		s.h.rolled++
	}
	return nil, nil
}
func bundle(t *testing.T, root, body string) {
	t.Helper()
	dir := filepath.Join(root, ".harbour/extensions")
	os.MkdirAll(dir, 0700)
	sum := sha256.Sum256([]byte(body))
	hash := hex.EncodeToString(sum[:])
	os.WriteFile(filepath.Join(dir, hash+".js"), []byte(body), 0600)
	raw, _ := json.Marshal(Manifest{APIVersion: 1, Build: hash, Entries: []Entry{{Kind: "route", File: hash + ".js", Hash: hash, Source: "functions/test.ts"}}})
	os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600)
}
func TestExecutionReloadAndRollback(t *testing.T) {
	root := t.TempDir()
	h := &fakeHost{}
	bundle(t, root, `var HarbourEntry={default:{kind:'route',method:'GET',path:'/test',handler:async function(ctx){const rows=await ctx.records.list('notes');return ctx.json({count:rows.length});}}};`)
	m, err := New(root, h)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	request := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.Handler(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest("GET", "/api/custom/project/test", nil))
		return w
	}
	if w := request(); w.Code != 200 || !strings.Contains(w.Body.String(), `"count":1`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if h.auth != "admin" {
		t.Fatal("default route auth is not admin")
	}
	bundle(t, root, `var HarbourEntry={default:{kind:'route',method:'GET',path:'/test',handler:function(ctx){return ctx.json('new')}}};`)
	if err = m.Reload(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(request().Body.String(), "new") {
		t.Fatal("reload not visible")
	}
	bundle(t, root, `var HarbourEntry={default:{kind:'route',method:'GET',path:'/test'}};`)
	if err = m.Reload(); err == nil {
		t.Fatal("invalid reload accepted")
	}
	if !strings.Contains(request().Body.String(), "new") {
		t.Fatal("last valid generation lost")
	}
	bundle(t, root, `var HarbourEntry={default:{kind:'route',method:'GET',path:'/test',handler:function(ctx){ctx.fail(422,'invalid')}}};`)
	if err = m.Reload(); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != 422 {
		t.Fatalf("explicit error status: %d", w.Code)
	}
	bundle(t, root, `var HarbourEntry={default:{kind:'route',method:'GET',path:'/test',handler:function(ctx){return undefined}}};`)
	if err = m.Reload(); err != nil {
		t.Fatal(err)
	}
	if w := request(); w.Code != 500 {
		t.Fatal("invalid response accepted")
	}
	if h.rolled != 2 {
		t.Fatalf("failed handlers committed: %+v", h)
	}
}
func TestDeadlineAndAPICompatibility(t *testing.T) {
	root := t.TempDir()
	h := &fakeHost{}
	bundle(t, root, `var HarbourEntry={default:{kind:'route',method:'GET',path:'/test',handler:function(){while(true){}}}};`)
	m, err := New(root, h)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _, err = m.invoke(ctx, nil, nil, m.current.Load().definitions[0], nil)
	if err == nil {
		t.Fatal("infinite loop escaped deadline")
	}
	if h.rolled != 1 {
		t.Fatal("deadline committed")
	}
	raw := []byte(`{"apiVersion":99,"entries":[]}`)
	os.WriteFile(filepath.Join(root, ".harbour/extensions/manifest.json"), raw, 0600)
	if err = m.Reload(); err == nil {
		t.Fatal("incompatible API accepted")
	}
}
