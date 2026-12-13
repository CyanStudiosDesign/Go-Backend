package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/objectstorage"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
	"github.com/lib/pq"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"
)

type bucketService struct {
	store  objectstorage.Store
	secret string
	admin  *auth.Service
	users  *projectauth.Service
}
type bucket struct {
	ID       string   `json:"id"`
	Public   bool     `json:"public"`
	Provider string   `json:"provider"`
	MaxBytes int64    `json:"max_bytes"`
	MIMEs    []string `json:"mime_types"`
}
type bucketObject struct {
	ID            string    `json:"id"`
	Bucket        string    `json:"bucket_id"`
	Owner         string    `json:"owner_id"`
	Filename      string    `json:"filename"`
	MIME          string    `json:"mime_type"`
	Size          int64     `json:"size_bytes"`
	Created       time.Time `json:"created_at"`
	key, provider string
	public        bool
}

func (b *bucketService) identity(r *http.Request) (string, bool) {
	if c, e := r.Cookie(auth.CookieName); e == nil {
		if _, e = b.admin.Validate(r.Context(), c.Value); e == nil {
			return "", true
		}
	}
	if u, e := b.users.Validate(r.Context(), projectauth.BearerToken(r)); e == nil {
		return u.ID, false
	}
	return "", false
}
func (b *bucketService) object(ctx context.Context, id string) (bucketObject, error) {
	var o bucketObject
	err := db.DB().QueryRowContext(ctx, `SELECT o.id,o.bucket_id,COALESCE(o.owner_id::text,''),o.filename,o.mime_type,o.size_bytes,o.created_at,o.storage_key,b.provider,b.public FROM storage_objects o JOIN storage_buckets b ON b.id=o.bucket_id WHERE o.id=$1 AND o.deleted_at IS NULL`, id).Scan(&o.ID, &o.Bucket, &o.Owner, &o.Filename, &o.MIME, &o.Size, &o.Created, &o.key, &o.provider, &o.public)
	if err == sql.ErrNoRows {
		return o, db.ErrNotFound
	}
	return o, err
}
func (b *bucketService) getBucket(ctx context.Context, id string) (bucket, error) {
	var v bucket
	err := db.DB().QueryRowContext(ctx, "SELECT id,public,provider,max_bytes,mime_types FROM storage_buckets WHERE id=$1", id).Scan(&v.ID, &v.Public, &v.Provider, &v.MaxBytes, pq.Array(&v.MIMEs))
	if err == sql.ErrNoRows {
		return v, db.ErrNotFound
	}
	return v, err
}
func (b *bucketService) signature(id string, expires int64) string {
	h := hmac.New(sha256.New, []byte(b.secret))
	fmt.Fprintf(h, "bucket-object:%s:%d", id, expires)
	return hex.EncodeToString(h.Sum(nil))
}
func (b *bucketService) download(w http.ResponseWriter, r *http.Request, signed bool) {
	o, err := b.object(r.Context(), r.PathValue("object"))
	if err != nil {
		handleError(w, err)
		return
	}
	if signed {
		expiry, err := strconv.ParseInt(r.URL.Query().Get("expires"), 10, 64)
		sig, e := hex.DecodeString(r.URL.Query().Get("signature"))
		expected, _ := hex.DecodeString(b.signature(o.ID, expiry))
		if err != nil || e != nil || expiry <= time.Now().Unix() || expiry > time.Now().Add(15*time.Minute).Unix() || !hmac.Equal(sig, expected) {
			httpx.WriteError(w, 401, "invalid or expired signed URL")
			return
		}
	} else {
		owner, admin := b.identity(r)
		if !o.public && !admin && (owner == "" || owner != o.Owner) {
			handleError(w, db.ErrNotFound)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 55*time.Second)
	defer cancel()
	file, err := b.store.Get(ctx, o.provider, o.key)
	if err != nil {
		httpx.WriteError(w, 503, "object storage unavailable")
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", o.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": o.Filename}))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(o.Size, 10))
	_, _ = io.Copy(w, io.LimitReader(file, o.Size))
}
func (b *bucketService) upload(w http.ResponseWriter, r *http.Request) {
	owner, admin := b.identity(r)
	if !admin && owner == "" {
		httpx.WriteError(w, 401, "authentication required")
		return
	}
	v, err := b.getBucket(r.Context(), r.PathValue("bucket"))
	if err != nil {
		handleError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, v.MaxBytes+(1<<20))
	if err = r.ParseMultipartForm(1 << 20); err != nil {
		httpx.WriteError(w, 400, "invalid or oversized upload")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil || header.Size > v.MaxBytes || header.Size < 1 {
		if file != nil {
			file.Close()
		}
		httpx.WriteError(w, 400, "file is missing or exceeds bucket limit")
		return
	}
	defer file.Close()
	prefix := make([]byte, 512)
	n, _ := file.Read(prefix)
	kind, _, _ := mime.ParseMediaType(http.DetectContentType(prefix[:n]))
	allowed := false
	for _, m := range v.MIMEs {
		allowed = allowed || m == kind
	}
	if !allowed {
		httpx.WriteError(w, 400, "file type not allowed in bucket")
		return
	}
	if _, err = file.Seek(0, 0); err != nil {
		handleError(w, err)
		return
	}
	random := make([]byte, 16)
	if _, err = rand.Read(random); err != nil {
		handleError(w, err)
		return
	}
	key := hex.EncodeToString(random)
	id := fmt.Sprintf("%s-%s-%s-%s-%s", key[:8], key[8:12], key[12:16], key[16:20], key[20:])
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	// Reserve cleanup before writing bytes; a crash cannot leave an untracked upload.
	if _, err = db.DB().ExecContext(ctx, "INSERT INTO storage_retired_keys(storage_key,provider,available_at) VALUES($1,$2,now()+interval '1 hour')", key, v.Provider); err != nil {
		handleError(w, err)
		return
	}
	if err = b.store.Put(ctx, v.Provider, key, kind, header.Size, file); err != nil {
		httpx.WriteError(w, 503, "upload storage unavailable; cleanup is queued")
		return
	}
	tx, err := db.TransactionPool().BeginTx(ctx, nil)
	if err != nil {
		handleError(w, err)
		return
	}
	defer tx.Rollback()
	var ownerValue any
	if owner != "" {
		ownerValue = owner
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO storage_objects(id,bucket_id,owner_id,storage_key,filename,mime_type,size_bytes) VALUES($1,$2,$3,$4,$5,$6,$7)", id, v.ID, ownerValue, key, header.Filename, kind, header.Size)
	if err == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM storage_retired_keys WHERE storage_key=$1", key)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		handleError(w, err)
		return
	}
	o, err := b.object(ctx, id)
	if err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 201, o)
}
func (b *bucketService) collect(ctx context.Context) {
	tx, err := db.TransactionPool().BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT storage_key,provider FROM storage_retired_keys WHERE available_at<=now() LIMIT 20 FOR UPDATE SKIP LOCKED")
	if err != nil {
		return
	}
	type key struct{ name, provider string }
	keys := []key{}
	for rows.Next() {
		var k key
		if rows.Scan(&k.name, &k.provider) != nil {
			rows.Close()
			return
		}
		keys = append(keys, k)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return
	}
	for _, k := range keys {
		if err = b.store.Delete(ctx, k.provider, k.name); err != nil {
			_, err = tx.ExecContext(ctx, "UPDATE storage_retired_keys SET available_at=now()+interval '1 minute' WHERE storage_key=$1", k.name)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM storage_objects WHERE storage_key=$1 AND deleted_at IS NOT NULL", k.name)
			if err == nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM storage_retired_keys WHERE storage_key=$1", k.name)
			}
		}
		if err != nil {
			return
		}
	}
	_ = tx.Commit()
}
func BucketRoutes(ctx context.Context, mux *http.ServeMux, admin *auth.Service, users *projectauth.Service, directory, secret string) (func(), error) {
	b := &bucketService{store: objectstorage.Store{Directory: filepath.Join(directory, "buckets")}, secret: secret, admin: admin, users: users}
	if err := os.MkdirAll(b.store.Directory, 0700); err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, fmt.Errorf("storage signing secret required")
	}
	protected := func(pattern string, f http.HandlerFunc) { mux.Handle(pattern, admin.RequireAuth(f)) }
	protected("GET /admin/storage/buckets", func(w http.ResponseWriter, r *http.Request) {
		writeQuery(w, r, "SELECT id,public,provider,max_bytes,array_to_json(mime_types) AS mime_types FROM storage_buckets ORDER BY id")
	})
	protected("POST /admin/storage/buckets", func(w http.ResponseWriter, r *http.Request) {
		var v bucket
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		if !regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`).MatchString(v.ID) || v.MaxBytes < 1 || v.MaxBytes > 50<<20 || len(v.MIMEs) == 0 || len(v.MIMEs) > 20 {
			handleError(w, db.ErrInvalid)
			return
		}
		for _, m := range v.MIMEs {
			parsed, _, e := mime.ParseMediaType(m)
			if e != nil || parsed != m {
				handleError(w, db.ErrInvalid)
				return
			}
		}
		if err := b.store.Ready(r.Context(), v.Provider); err != nil {
			httpx.WriteError(w, 400, "configure the selected storage provider first")
			return
		}
		_, err := db.DB().ExecContext(r.Context(), "INSERT INTO storage_buckets(id,public,provider,max_bytes,mime_types) VALUES($1,$2,$3,$4,$5)", v.ID, v.Public, v.Provider, v.MaxBytes, pq.Array(v.MIMEs))
		writeResult(w, err)
	})
	protected("PATCH /admin/storage/buckets/{bucket}", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Public bool `json:"public"`
		}
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		_, err := db.DB().ExecContext(r.Context(), "UPDATE storage_buckets SET public=$2 WHERE id=$1", r.PathValue("bucket"), v.Public)
		writeResult(w, err)
	})
	protected("DELETE /admin/storage/buckets/{bucket}", func(w http.ResponseWriter, r *http.Request) {
		_, err := db.DB().ExecContext(r.Context(), "DELETE FROM storage_buckets WHERE id=$1", r.PathValue("bucket"))
		writeResult(w, err)
	})
	mux.HandleFunc("POST /api/storage/v1/buckets/{bucket}/objects", b.upload)
	mux.HandleFunc("GET /api/storage/v1/buckets/{bucket}/objects", func(w http.ResponseWriter, r *http.Request) {
		owner, admin := b.identity(r)
		if !admin && owner == "" {
			httpx.WriteError(w, 401, "authentication required")
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		if page > 1000000 {
			handleError(w, db.ErrInvalid)
			return
		}
		writeQuery(w, r, "SELECT id,bucket_id,COALESCE(owner_id::text,'') AS owner_id,filename,mime_type,size_bytes,created_at FROM storage_objects WHERE bucket_id=$1 AND deleted_at IS NULL AND ($2 OR owner_id::text=$3) ORDER BY created_at DESC,id LIMIT 50 OFFSET $4", r.PathValue("bucket"), admin, owner, (page-1)*50)
	})
	mux.HandleFunc("GET /api/storage/v1/objects/{object}", func(w http.ResponseWriter, r *http.Request) { b.download(w, r, false) })
	mux.HandleFunc("GET /api/storage/v1/signed/{object}", func(w http.ResponseWriter, r *http.Request) { b.download(w, r, true) })
	mux.HandleFunc("POST /api/storage/v1/objects/{object}/sign", func(w http.ResponseWriter, r *http.Request) {
		owner, admin := b.identity(r)
		o, err := b.object(r.Context(), r.PathValue("object"))
		if err != nil {
			handleError(w, err)
			return
		}
		if !admin && (owner == "" || owner != o.Owner) {
			handleError(w, db.ErrNotFound)
			return
		}
		var v struct {
			Expires int64 `json:"expires_in"`
		}
		if !httpx.ReadJSON(w, r, &v) {
			return
		}
		if v.Expires < 1 || v.Expires > 900 {
			handleError(w, db.ErrInvalid)
			return
		}
		expiry := time.Now().Unix() + v.Expires
		httpx.WriteJSON(w, 200, map[string]any{"path": fmt.Sprintf("/api/storage/v1/signed/%s?expires=%d&signature=%s", o.ID, expiry, b.signature(o.ID, expiry)), "expires_at": expiry})
	})
	mux.HandleFunc("DELETE /api/storage/v1/objects/{object}", func(w http.ResponseWriter, r *http.Request) {
		owner, admin := b.identity(r)
		o, err := b.object(r.Context(), r.PathValue("object"))
		if err != nil {
			handleError(w, err)
			return
		}
		if !admin && (owner == "" || owner != o.Owner) {
			handleError(w, db.ErrNotFound)
			return
		}
		tx, err := db.TransactionPool().BeginTx(r.Context(), nil)
		if err != nil {
			handleError(w, err)
			return
		}
		defer tx.Rollback()
		_, err = tx.ExecContext(r.Context(), "UPDATE storage_objects SET deleted_at=now() WHERE id=$1", o.ID)
		if err == nil {
			_, err = tx.ExecContext(r.Context(), "INSERT INTO storage_retired_keys(storage_key,provider) VALUES($1,$2) ON CONFLICT(storage_key) DO UPDATE SET available_at=now()", o.key, o.provider)
		}
		if err == nil {
			err = tx.Commit()
		}
		writeResult(w, err)
	})
	worker, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-worker.Done():
				return
			case <-ticker.C:
				work, stop := context.WithTimeout(worker, 20*time.Second)
				b.collect(work)
				stop()
			}
		}
	}()
	return func() { cancel(); wg.Wait() }, nil
}
