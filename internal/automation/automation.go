// Package automation runs persistent scheduled jobs and the transactional outbox.
package automation

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/pkg/jobs"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Sender interface {
	Send(context.Context, string, string, string) error
}
type Config struct {
	URL       string `json:"url,omitempty"`
	SecretEnv string `json:"secret_env,omitempty"`
	To        string `json:"to,omitempty"`
	Subject   string `json:"subject,omitempty"`
	Body      string `json:"body,omitempty"`
	Task      string `json:"task,omitempty"`
}
type Integration struct {
	Cron       string     `json:"cron_expression"`
	Timezone   string     `json:"timezone"`
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Enabled    bool       `json:"enabled"`
	Collection string     `json:"collection"`
	Events     []string   `json:"events"`
	Kind       string     `json:"kind"`
	Config     Config     `json:"config"`
	Interval   int        `json:"interval_seconds"`
	NextRun    *time.Time `json:"next_run"`
}

func Validate(v Integration) error {
	if v.Cron != "" {
		if v.Interval != 0 {
			return fmt.Errorf("choose cron or interval, not both")
		}
		if _, err := NextCron(v.Cron, v.Timezone, time.Now()); err != nil {
			return err
		}
	}

	if len(v.Name) < 1 || len(v.Name) > 100 || v.Interval != 0 && (v.Interval < 10 || v.Interval > 31536000) {
		return fmt.Errorf("invalid name or schedule interval")
	}
	for _, event := range v.Events {
		if event != "create" && event != "update" && event != "delete" {
			return fmt.Errorf("invalid event")
		}
	}
	switch v.Kind {
	case "webhook":
		u, err := url.Parse(v.Config.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("valid HTTP(S) URL without credentials or fragment required")
		}
		if len(v.Config.SecretEnv) > 100 || strings.ContainsAny(v.Config.SecretEnv, "\r\n =") {
			return fmt.Errorf("invalid signing secret environment name")
		}
	case "email":
		if v.Config.To == "" || v.Config.Subject == "" {
			return fmt.Errorf("email recipient and subject required")
		}
	case "task":
		if v.Config.Task == "" {
			return fmt.Errorf("registered task name required")
		}
	default:
		return fmt.Errorf("kind must be webhook, email or task")
	}
	return nil
}
func Start(ctx context.Context, pool *sql.DB, sender Sender, directories ...string) func() {
	worker, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	if len(directories) > 0 && directories[0] != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-worker.Done():
					return
				case <-ticker.C:
					collectFiles(worker, pool, directories[0])
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-worker.Done():
				return
			case <-ticker.C:
				tick(worker, pool, sender)
			}
		}
	}()
	return func() { cancel(); wg.Wait() }
}
func tick(ctx context.Context, pool *sql.DB, sender Sender) {
	// The scheduler advances a locked schedule and enqueues its job atomically.
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT id,interval_seconds,cron_expression,timezone FROM cyan_integrations WHERE enabled AND next_run<=now() FOR UPDATE SKIP LOCKED")
	if err != nil {
		return
	}
	type due struct {
		id         int64
		interval   int
		cron, zone string
	}
	items := []due{}
	for rows.Next() {
		var v due
		if rows.Scan(&v.id, &v.interval, &v.cron, &v.zone) != nil {
			rows.Close()
			return
		}
		items = append(items, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return
	}
	for _, v := range items {
		if _, err = tx.ExecContext(ctx, "INSERT INTO cyan_jobs(integration_id,payload) VALUES($1,'{\"operation\":\"schedule\"}')", v.id); err != nil {
			return
		}
		if v.cron != "" {
			var next time.Time
			next, err = NextCron(v.cron, v.zone, time.Now())
			if err == nil {
				_, err = tx.ExecContext(ctx, "UPDATE cyan_integrations SET next_run=$2 WHERE id=$1", v.id, next)
			}
		} else if v.interval > 0 {
			_, err = tx.ExecContext(ctx, "UPDATE cyan_integrations SET next_run=now()+$2*interval '1 second' WHERE id=$1", v.id, v.interval)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE cyan_integrations SET next_run=NULL WHERE id=$1", v.id)
		}
		if err != nil {
			return
		}
	}
	if err = tx.Commit(); err != nil {
		return
	}
	// Recover exhausted leases after a crash; other leases can be claimed again.
	_, _ = pool.ExecContext(ctx, "UPDATE cyan_jobs SET status='failed',last_error='worker lease expired after final attempt' WHERE status='running' AND locked_until<now() AND attempts>=5")
	for i := 0; i < 10; i++ {
		if !runOne(ctx, pool, sender) {
			return
		}
	}
}
func runOne(ctx context.Context, pool *sql.DB, sender Sender) bool {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	var id int64
	var attempt int
	var payload, raw []byte
	var kind string
	err = tx.QueryRowContext(ctx, `SELECT j.id,j.attempts,j.payload,i.kind,i.config FROM cyan_jobs j JOIN cyan_integrations i ON i.id=j.integration_id
 WHERE i.enabled AND j.attempts<5 AND ((j.status='pending' AND j.available_at<=now()) OR (j.status='running' AND j.locked_until<now()))
 ORDER BY j.id FOR UPDATE OF j SKIP LOCKED LIMIT 1`).Scan(&id, &attempt, &payload, &kind, &raw)
	if err != nil {
		return false
	}
	_, err = tx.ExecContext(ctx, "UPDATE cyan_jobs SET status='running',attempts=attempts+1,locked_until=now()+interval '60 seconds' WHERE id=$1", id)
	if err != nil {
		return false
	}
	if tx.Commit() != nil {
		return false
	}
	var config Config
	err = json.Unmarshal(raw, &config)
	work, cancel := context.WithTimeout(ctx, 20*time.Second)
	if err == nil {
		err = deliver(work, kind, config, payload, id, sender)
	}
	cancel()
	status := "complete"
	message := ""
	delay := time.Duration(1<<attempt) * 10 * time.Second
	if err != nil {
		status = "pending"
		message = "delivery failed; check destination, credentials and provider availability"
		if attempt >= 4 {
			status = "failed"
		}
	}
	// Persist outcomes with a fresh context even if shutdown cancelled delivery.
	save, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	_, _ = pool.ExecContext(save, "UPDATE cyan_jobs SET status=$2,last_error=$3,locked_until=NULL,available_at=now()+$4*interval '1 second' WHERE id=$1 AND attempts=$5", id, status, message, int(delay.Seconds()), attempt+1)
	return true
}
func template(text string, payload []byte) string {
	var event map[string]any
	_ = json.Unmarshal(payload, &event)
	for _, key := range []string{"collection", "operation"} {
		text = strings.ReplaceAll(text, "{{"+key+"}}", fmt.Sprint(event[key]))
	}
	for _, side := range []string{"before", "after"} {
		if row, ok := event[side].(map[string]any); ok {
			for key, value := range row {
				text = strings.ReplaceAll(text, "{{"+side+"."+key+"}}", fmt.Sprint(value))
			}
		}
	}
	return text
}
func deliver(ctx context.Context, kind string, c Config, payload []byte, id int64, sender Sender) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("task handler panicked")
		}
	}()
	switch kind {
	case "task":
		return jobs.Run(ctx, c.Task, payload)
	case "email":
		if sender == nil {
			return errors.New("SMTP unavailable")
		}
		to := template(c.To, payload)
		subject := template(c.Subject, payload)
		if _, err = mail.ParseAddress(to); err != nil {
			return err
		}
		if strings.ContainsAny(to+subject, "\r\n") {
			return errors.New("invalid email header")
		}
		return sender.Send(ctx, to, subject, template(c.Body, payload))
	case "webhook":
		transport := &http.Transport{Proxy: nil, DialContext: safeDial, TLSHandshakeTimeout: 5 * time.Second}
		defer transport.CloseIdleConnections()
		client := &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect rejected") }}
		request, err := http.NewRequestWithContext(ctx, "POST", c.URL, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Cyan-Delivery", strconv.FormatInt(id, 10))
		request.Header.Set("User-Agent", "Cyan-Backend-Webhooks")
		if c.SecretEnv != "" {
			secret := os.Getenv(c.SecretEnv)
			if secret == "" {
				return errors.New("missing webhook secret")
			}
			stamp := strconv.FormatInt(time.Now().Unix(), 10)
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(stamp + "."))
			mac.Write(payload)
			request.Header.Set("X-Cyan-Timestamp", stamp)
			request.Header.Set("X-Cyan-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return errors.New("destination rejected request")
		}
		return nil
	}
	return errors.New("unknown task kind")
}
func safeDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, address := range addresses {
		ip := address.IP
		if os.Getenv("GB_INTEGRATIONS_ALLOW_PRIVATE") != "true" && (!ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()) {
			return nil, errors.New("private network destinations disabled")
		}
	}
	if len(addresses) == 0 {
		return nil, errors.New("no destination address")
	}
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(addresses[0].IP.String(), port))
}
