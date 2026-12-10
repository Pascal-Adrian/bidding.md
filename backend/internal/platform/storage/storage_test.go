package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newDisk(t *testing.T) (*LocalDisk, string) {
	t.Helper()
	root := t.TempDir()
	d, err := NewLocalDisk(root, "/media/")
	if err != nil {
		t.Fatal(err)
	}
	return d, root
}

func TestLocalDiskPutDelete(t *testing.T) {
	d, root := newDisk(t)
	ctx := context.Background()
	key := "listings/abc/photo.jpg"

	if err := d.Put(ctx, key, strings.NewReader("first")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := d.Put(ctx, key, strings.NewReader("second")); err != nil { // replaces
		t.Fatalf("Put again: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "listings", "abc", "photo.jpg"))
	if err != nil || string(got) != "second" {
		t.Fatalf("file = %q, %v; want %q", got, err, "second")
	}
	entries, _ := os.ReadDir(filepath.Join(root, "listings", "abc"))
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want only the photo (no temp files left)", len(entries))
	}
	if got := d.URL(key); got != "/media/listings/abc/photo.jpg" {
		t.Errorf("URL = %q", got)
	}

	if err := d.Delete(ctx, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "listings", "abc", "photo.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file still there after Delete: %v", err)
	}
	if err := d.Delete(ctx, key); err != nil {
		t.Errorf("Delete of a missing file = %v, want nil", err)
	}
}

func TestLocalDiskCopy(t *testing.T) {
	d, root := newDisk(t)
	ctx := context.Background()
	if err := d.Put(ctx, "listings/a/1.jpg", strings.NewReader("photo")); err != nil {
		t.Fatal(err)
	}
	if err := d.Copy(ctx, "listings/a/1.jpg", "listings/b/2.jpg"); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	// The copy is its own file: deleting the original leaves it.
	if err := d.Delete(ctx, "listings/a/1.jpg"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "listings", "b", "2.jpg"))
	if err != nil || string(got) != "photo" {
		t.Errorf("copy = %q, %v; want %q", got, err, "photo")
	}
	if err := d.Copy(ctx, "listings/missing.jpg", "listings/c.jpg"); err == nil {
		t.Error("Copy of a missing file = nil, want an error")
	}
	if err := d.Copy(ctx, "../etc/passwd", "listings/c.jpg"); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("Copy from outside the root = %v, want ErrInvalidKey", err)
	}
}

func TestLocalDiskInvalidKeys(t *testing.T) {
	d, _ := newDisk(t)
	for _, key := range []string{"", ".", "../escape.jpg", "/etc/passwd", "a/../../b", "a//b", `a\..\b`, "./a"} {
		if err := d.Put(context.Background(), key, strings.NewReader("x")); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("Put(%q) error = %v, want ErrInvalidKey", key, err)
		}
		if err := d.Delete(context.Background(), key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("Delete(%q) error = %v, want ErrInvalidKey", key, err)
		}
	}
}

// failingReader fails after the first read, like a client that disconnects mid-upload.
type failingReader struct{ done bool }

func (f *failingReader) Read(p []byte) (int, error) {
	if f.done {
		return 0, errors.New("connection reset")
	}
	f.done = true
	return copy(p, "partial"), nil
}

func TestLocalDiskFailedPutLeavesNothing(t *testing.T) {
	d, root := newDisk(t)
	if err := d.Put(context.Background(), "listings/x/p.jpg", &failingReader{}); err == nil {
		t.Fatal("Put with a failing reader succeeded")
	}
	entries, _ := os.ReadDir(filepath.Join(root, "listings", "x"))
	if len(entries) != 0 {
		t.Errorf("left %d files behind", len(entries))
	}
}

func TestLocalDiskHandler(t *testing.T) {
	d, root := newDisk(t)
	if err := d.Put(context.Background(), "listings/abc/p.jpg", strings.NewReader("jpeg bytes")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "listings", "abc", ".upload-123"), []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := http.StripPrefix("/media", d.Handler())

	tests := []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{path: "/media/listings/abc/p.jpg", wantStatus: http.StatusOK, wantBody: "jpeg bytes"},
		{path: "/media/listings/abc/", wantStatus: http.StatusNotFound},            // no directory listing
		{path: "/media/listings/abc", wantStatus: http.StatusNotFound},             // directory without slash
		{path: "/media/", wantStatus: http.StatusNotFound},                         // root
		{path: "/media/listings/abc/.upload-123", wantStatus: http.StatusNotFound}, // temp file
		{path: "/media/listings/abc/missing.jpg", wantStatus: http.StatusNotFound},
		{path: "/media/../storage.go", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			body, _ := io.ReadAll(rec.Body)
			if rec.Code != tt.wantStatus || (tt.wantBody != "" && string(body) != tt.wantBody) {
				t.Errorf("GET %s = %d %q, want %d %q", tt.path, rec.Code, body, tt.wantStatus, tt.wantBody)
			}
			if tt.wantStatus == http.StatusOK && rec.Header().Get("Cache-Control") == "" {
				t.Error("no Cache-Control on a served file")
			}
		})
	}
}
