package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
	"github.com/lib/pq"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type realtimeHub struct {
	mu      sync.Mutex
	clients map[chan string]string
}

func (h *realtimeHub) publish(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	parts := strings.SplitN(id, ":", 2)
	for client, collection := range h.clients {
		if id != "*" {
			if len(parts) != 2 || parts[0] != collection {
				continue
			}
		}
		message := id
		if id != "*" {
			message = parts[1]
		}
		select {
		case client <- message:
		default:
		drain:
			for {
				select {
				case <-client:
				default:
					break drain
				}
			}
			client <- "*"
		}
	}
}
func (h *realtimeHub) add(collection string) (chan string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.clients) >= 256 {
		return nil, false
	}
	c := make(chan string, 32)
	h.clients[c] = collection
	return c, true
}
func (h *realtimeHub) remove(c chan string) { h.mu.Lock(); defer h.mu.Unlock(); delete(h.clients, c) }
func RealtimeRoutes(ctx context.Context, mux *http.ServeMux, dsn string, admin *auth.Service, users *projectauth.Service) (func(), error) {
	h := &realtimeHub{clients: map[chan string]string{}}
	listener := pq.NewListener(dsn, time.Second, 30*time.Second, func(event pq.ListenerEventType, err error) {
		if event == pq.ListenerEventReconnected {
			h.publish("*")
		}
	})
	if err := listener.Listen("cyan_records"); err != nil {
		listener.Close()
		return nil, err
	}
	worker, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-worker.Done():
				return
			case notification, ok := <-listener.Notify:
				if !ok {
					return
				}
				if notification == nil {
					h.publish("*")
				} else {
					h.publish(notification.Extra)
				}
			}
		}
	}()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		collection := r.PathValue("collection")
		if _, err := db.GetColumns(collection); err != nil {
			handleError(w, err)
			return
		}
		filterID := r.URL.Query().Get("id")
		if filterID != "" {
			if id, err := strconv.Atoi(filterID); err != nil || id < 1 {
				handleError(w, db.ErrInvalid)
				return
			}
		}
		client, ok := h.add(collection)
		if !ok {
			httpx.WriteError(w, 503, "realtime connection limit reached")
			return
		}
		defer h.remove(client)
		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Time{}); err != nil {
			httpx.WriteError(w, 500, "streaming unavailable")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		send := func(event string, data any) bool {
			raw, err := json.Marshal(data)
			if err != nil || len(raw) > 1<<20 {
				return false
			}
			_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
			if err == nil {
				err = controller.Flush()
			}
			_ = controller.SetWriteDeadline(time.Time{})
			return err == nil
		}
		if !send("resync", map[string]string{"collection": collection, "reason": "connected; fetch a current snapshot"}) {
			return
		}
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-worker.Done():
				return
			case <-heartbeat.C:
				check, stopCheck := context.WithTimeout(r.Context(), 5*time.Second)
				_, checkErr := resolveCollection(r.WithContext(check), collection, "read")
				stopCheck()
				if checkErr != nil {
					return
				}
				if !send("resync", map[string]string{"collection": collection, "reason": "permission refresh"}) {
					return
				}
			case id := <-client:
				if id == "*" {
					if !send("resync", map[string]string{"collection": collection, "reason": "notification gap; refetch records"}) {
						return
					}
					continue
				}
				work, stop := context.WithTimeout(r.Context(), 5*time.Second)
				var name, operation string
				var recordID int64
				var beforeRaw, afterRaw []byte
				err := db.DB().QueryRowContext(work, `SELECT a.table_name,a.record_id,a.operation,a.before_data,a.after_data FROM cyan_audit a WHERE a.id=$1 AND a.table_name=$2 AND a.relation_oid=to_regclass('public.'||quote_ident(a.table_name))`, id, collection).Scan(&name, &recordID, &operation, &beforeRaw, &afterRaw)
				if err != nil || name != collection || filterID != "" && filterID != strconv.FormatInt(recordID, 10) {
					stop()
					continue
				}
				target, err := resolveCollection(r.WithContext(work), collection, "read")
				if err != nil {
					stop()
					return
				}
				before, after := map[string]any{}, map[string]any{}
				_ = json.Unmarshal(beforeRaw, &before)
				_ = json.Unmarshal(afterRaw, &after)
				ownerColumn, owner := ownerScope(target)
				wasVisible, err := db.SnapshotVisible(target.Context(), collection, before, ownerColumn, owner)
				if err != nil {
					stop()
					if !send("resync", map[string]string{"collection": collection}) {
						return
					}
					continue
				}
				isVisible, err := db.SnapshotVisible(target.Context(), collection, after, ownerColumn, owner)
				if err != nil {
					stop()
					if !send("resync", map[string]string{"collection": collection}) {
						return
					}
					continue
				}
				if !wasVisible && !isVisible {
					stop()
					continue
				}
				payload := map[string]any{"collection": collection, "id": recordID}
				event := operation
				if !isVisible {
					event = "delete"
					payload["record"] = nil
				} else { // Fetch current authorized state rather than exposing historical fields after a later revocation.
					row, e := db.GetRowScoped(target.Context(), collection, int(recordID), "read", ownerColumn, owner)
					if e != nil {
						stop()
						if !send("resync", map[string]string{"collection": collection}) {
							return
						}
						continue
					}
					if err = readFields(target, []map[string]any{row}); err != nil {
						stop()
						return
					}
					sanitizeRow(collection, row)
					payload["record"] = row
					if !wasVisible {
						event = "create"
					}
				}
				stop()
				if !send(event, payload) {
					return
				}
			}
		}
	})
	mux.Handle("GET /api/{collection}/realtime", withResolver(admin, users, collectionAccess(admin, users, "read", handler)))
	return func() { cancel(); _ = listener.Close(); wg.Wait() }, nil
}
