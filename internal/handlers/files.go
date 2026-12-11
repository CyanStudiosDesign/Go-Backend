package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/CyanStudiosDesign/Go-Backend/internal/auth"
	"github.com/CyanStudiosDesign/Go-Backend/internal/db"
	"github.com/CyanStudiosDesign/Go-Backend/internal/httpx"
	"github.com/CyanStudiosDesign/Go-Backend/internal/projectauth"
)

type fileService struct{ root string }

type storageKey struct{}

func WithFileStorage(root string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), storageKey{}, root)))
	})
}

func removeStoredFiles(r *http.Request, keys []string) {
	root, _ := r.Context().Value(storageKey{}).(string)
	if root == "" {
		return
	}
	for _, key := range keys {
		if len(key) == 32 && !strings.ContainsAny(key, "/\\.") {
			_ = os.Remove(filepath.Join(root, key))
		}
	}
}

func FileRoutes(mux *http.ServeMux, admin *auth.Service, users *projectauth.Service, root string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	s := &fileService{root: root}
	pattern := "/api/{collection}/{id}/files/{column}"
	mux.Handle("POST "+pattern, collectionAccess(admin, users, "update", http.HandlerFunc(s.upload)))
	mux.Handle("DELETE "+pattern, collectionAccess(admin, users, "update", http.HandlerFunc(s.remove)))
	mux.Handle("GET "+pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		field, err := db.GetFileField(r.PathValue("collection"), r.PathValue("column"))
		if err != nil {
			handleError(w, err)
			return
		}
		policies, err := db.GetFieldPermissions(r.PathValue("collection"))
		if err != nil {
			handleError(w, err)
			return
		}
		restricted := false
		for _, p := range policies {
			if p.Column == r.PathValue("column") && p.Read != "inherit" && p.Read != "public" {
				restricted = true
			}
		}
		if field.Protected || restricted {
			collectionAccess(admin, users, "read", http.HandlerFunc(s.download)).ServeHTTP(w, r)
		} else {
			s.download(w, r)
		}
	}))
	return nil
}

func SetFileFieldHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Protected *bool    `json:"protected"`
		MaxBytes  int64    `json:"max_bytes"`
		MIMETypes []string `json:"mime_types"`
	}
	if !httpx.ReadJSON(w, r, &body) {
		return
	}
	if body.Protected == nil {
		httpx.WriteError(w, 400, "protected must be explicitly specified")
		return
	}
	field := db.FileField{Protected: *body.Protected, MaxBytes: body.MaxBytes, MIMETypes: body.MIMETypes}
	for _, kind := range field.MIMETypes {
		parsed, _, err := mime.ParseMediaType(kind)
		if err != nil || parsed != kind || strings.Contains(kind, "*") {
			httpx.WriteError(w, 400, "mime_types must contain exact MIME types")
			return
		}
	}
	if err := db.SetFileField(r.PathValue("name"), r.PathValue("column"), field); err != nil {
		handleError(w, err)
		return
	}
	httpx.WriteJSON(w, 200, field)
}

func (s *fileService) upload(w http.ResponseWriter, r *http.Request) {
	if !checkFileField(w, r, true) {
		return
	}
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	if !targetOwnedByCaller(w, r, id) {
		return
	}
	field, err := db.GetFileField(r.PathValue("collection"), r.PathValue("column"))
	if err != nil {
		handleError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, field.MaxBytes+(64<<10))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		httpx.WriteError(w, 400, "invalid multipart upload or upload too large")
		return
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["file"]) != 1 || len(r.MultipartForm.Value) != 0 {
		httpx.WriteError(w, 400, "submit exactly one file part named file")
		return
	}
	input, header, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, 400, "file is required")
		return
	}
	defer input.Close()
	if header.Size < 1 || header.Size > field.MaxBytes {
		httpx.WriteError(w, 413, "file exceeds the configured size limit")
		return
	}
	buffer := make([]byte, 512)
	n, err := io.ReadFull(input, buffer)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		handleError(w, err)
		return
	}
	kind := strings.Split(http.DetectContentType(buffer[:n]), ";")[0]
	allowed := false
	for _, accepted := range field.MIMETypes {
		if accepted == kind {
			allowed = true
		}
	}
	if !allowed {
		httpx.WriteError(w, 400, "file content type is not allowed")
		return
	}
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		handleError(w, err)
		return
	}
	key := hex.EncodeToString(bytes)
	idText := fmt.Sprintf("%s-%s-%s-%s-%s", key[:8], key[8:12], key[12:16], key[16:20], key[20:])
	output, err := os.OpenFile(filepath.Join(s.root, key), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		handleError(w, err)
		return
	}
	keep := false
	defer func() {
		output.Close()
		if !keep {
			_ = os.Remove(filepath.Join(s.root, key))
		}
	}()
	written, err := io.Copy(output, io.LimitReader(io.MultiReader(strings.NewReader(string(buffer[:n])), input), field.MaxBytes+1))
	if err != nil || written > field.MaxBytes {
		httpx.WriteError(w, 413, "upload failed or exceeds the size limit")
		return
	}
	if err := output.Close(); err != nil {
		handleError(w, err)
		return
	}
	filename := filepath.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
	if len(filename) > 255 {
		filename = filename[:255]
	}
	file := &db.FileObject{ID: idText, StorageKey: key, Filename: filename, MIMEType: kind, Size: written}
	ownerColumn, owner := ownerScope(r)
	previous, err := db.ReplaceFile(r.Context(), r.PathValue("collection"), r.PathValue("column"), id, file, ownerColumn, owner)
	if err != nil {
		handleError(w, err)
		return
	}
	keep = true
	if len(previous) == 32 {
		_ = os.Remove(filepath.Join(s.root, previous))
	}
	httpx.WriteJSON(w, 201, file)
}

func (s *fileService) download(w http.ResponseWriter, r *http.Request) {
	if !checkFileField(w, r, false) {
		return
	}
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	if !targetOwnedByCaller(w, r, id) {
		return
	}
	ownerColumn, owner := ownerScope(r)
	file, err := db.CurrentFile(r.PathValue("collection"), r.PathValue("column"), id, ownerColumn, owner)
	if err != nil {
		handleError(w, err)
		return
	}
	if len(file.StorageKey) != 32 || strings.ContainsAny(file.StorageKey, "/\\.") {
		http.NotFound(w, r)
		return
	}
	input, err := os.Open(filepath.Join(s.root, file.StorageKey))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", file.MIMEType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, file.Filename, info.ModTime(), input)
}

func (s *fileService) remove(w http.ResponseWriter, r *http.Request) {
	if !checkFileField(w, r, true) {
		return
	}
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	ownerColumn, owner := ownerScope(r)
	if _, err := db.GetFileField(r.PathValue("collection"), r.PathValue("column")); err != nil {
		handleError(w, err)
		return
	}
	previous, err := db.ReplaceFile(r.Context(), r.PathValue("collection"), r.PathValue("column"), id, nil, ownerColumn, owner, r.PathValue("file"))
	if err != nil {
		handleError(w, err)
		return
	}
	if len(previous) == 32 {
		_ = os.Remove(filepath.Join(s.root, previous))
	}
	httpx.WriteJSON(w, 200, map[string]string{"message": "file removed"})
}
