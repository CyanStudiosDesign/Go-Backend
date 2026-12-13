package objectstorage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestLocalAndS3RoundTrip(t *testing.T) {
	ctx := context.Background()
	s := Store{Directory: t.TempDir()}
	key := strings.Repeat("a", 32)
	content := "hello object"
	if err := s.Put(ctx, "local", key, "text/plain", int64(len(content)), strings.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	reader, err := s.Get(ctx, "local", key)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(reader)
	reader.Close()
	if string(data) != content {
		t.Fatal(string(data))
	}
	if err = s.Delete(ctx, "local", key); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	objects := map[string][]byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			t.Error("missing AWS signature")
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "PUT":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			objects[r.URL.Path] = body
		case "GET":
			value, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(404)
				return
			}
			_, _ = w.Write(value)
		case "DELETE":
			delete(objects, r.URL.Path)
			w.WriteHeader(204)
		}
	}))
	defer server.Close()
	t.Setenv("GB_S3_BUCKET", "test")
	t.Setenv("GB_S3_ENDPOINT", server.URL)
	t.Setenv("GB_S3_ALLOW_INSECURE", "true")
	t.Setenv("GB_S3_ACCESS_KEY", "fake-access")
	t.Setenv("GB_S3_SECRET_KEY", "fake-secret")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	if err = s.Put(ctx, "s3", key, "text/plain", int64(len(content)), strings.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	reader, err = s.Get(ctx, "s3", key)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = io.ReadAll(reader)
	reader.Close()
	if string(data) != content {
		t.Fatalf("object payload changed: %q", data)
	}
	if err = s.Delete(ctx, "s3", key); err != nil {
		t.Fatal(err)
	}
}
