package observability

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type logFile struct {
	mu   sync.Mutex
	path string
}

func (f *logFile) Write(data []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if info, err := os.Stat(f.path); err == nil && info.Size() > 2<<20 {
		if err = os.Rename(f.path, f.path+".1"); err != nil {
			return 0, err
		}
	}
	out, err := os.OpenFile(f.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	return out.Write(data)
}
func Configure(directory string) (string, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	file := filepath.Join(directory, "server.jsonl")
	slog.SetDefault(slog.New(slog.NewJSONHandler(io.MultiWriter(os.Stderr, &logFile{path: file}), nil)))
	return file, nil
}
func Errors(file string) ([]map[string]any, error) {
	items := []map[string]any{}
	for _, name := range []string{file + ".1", file} {
		f, err := os.Open(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		scanner := bufio.NewScanner(io.LimitReader(f, 3<<20))
		scanner.Buffer(make([]byte, 4096), 64<<10)
		for scanner.Scan() {
			var entry map[string]any
			if json.Unmarshal(scanner.Bytes(), &entry) == nil && entry["level"] == "ERROR" {
				items = append(items, entry)
				if len(items) > 200 {
					items = items[1:]
				}
			}
		}
		err = scanner.Err()
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

type response struct {
	http.ResponseWriter
	status int
}

func (w *response) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *response) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(p)
}
func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func Requests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		writer := &response{ResponseWriter: w}
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.Error("request panic", "method", r.Method, "route", r.Pattern)
				if writer.status == 0 {
					http.Error(writer, "internal server error", 500)
				}
			}
			status := writer.status
			if status == 0 {
				status = 200
			}
			args := []any{"method", r.Method, "route", r.Pattern, "status", status, "duration_ms", time.Since(started).Milliseconds()}
			if status >= 500 {
				slog.Error("request failed", args...)
			} else {
				slog.Info("request completed", args...)
			}
		}()
		next.ServeHTTP(writer, r)
	})
}
