// Package storage keeps uploaded files (listing photos) behind the Storage interface, so the
// local disk used today can be replaced by S3-compatible storage without touching the modules.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Storage stores files under slash-separated keys such as "listings/<id>/<name>.jpg".
type Storage interface {
	// Put writes the file, replacing any file with the same key.
	Put(ctx context.Context, key string, r io.Reader) error
	// Copy writes a copy of the file at from under the key to (relisting copies a listing's
	// photos, so deleting one listing's photo never removes the other's).
	Copy(ctx context.Context, from, to string) error
	// Delete removes the file; a missing file is not an error.
	Delete(ctx context.Context, key string) error
	// URL is where browsers fetch the file.
	URL(key string) string
}

// ErrInvalidKey means a key is empty, absolute, or tries to leave the storage root ("..").
var ErrInvalidKey = errors.New("storage: invalid key")

// LocalDisk stores files in a directory and serves them over HTTP (Handler).
type LocalDisk struct {
	root    string // directory on disk
	baseURL string // URL prefix the Handler is mounted at, e.g. "/media"
}

var _ Storage = (*LocalDisk)(nil)

// NewLocalDisk creates root if needed. baseURL is where Handler will be mounted.
func NewLocalDisk(root, baseURL string) (*LocalDisk, error) {
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, fmt.Errorf("storage: create %s: %w", root, err)
	}
	return &LocalDisk{root: root, baseURL: strings.TrimRight(baseURL, "/")}, nil
}

// checkKey accepts only clean relative paths: fs.ValidPath rejects "..", leading "/", "./"
// and empty elements, so a key can never point outside root.
func checkKey(key string) error {
	if key == "" || key == "." || !fs.ValidPath(key) || strings.Contains(key, `\`) {
		return fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	return nil
}

// Put writes to a temporary file in the same directory and renames it into place, so a reader
// never sees a half-written file and a failed upload leaves nothing behind.
func (d *LocalDisk) Put(ctx context.Context, key string, r io.Reader) (err error) {
	if err := checkKey(key); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("storage: put %s: %w", key, err)
	}
	dst := filepath.Join(d.root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return fmt.Errorf("storage: put %s: %w", key, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".upload-*")
	if err != nil {
		return fmt.Errorf("storage: put %s: %w", key, err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name()) // already renamed on success, so this only cleans up failures
		}
	}()
	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("storage: put %s: %w", key, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("storage: put %s: %w", key, err)
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return fmt.Errorf("storage: put %s: %w", key, err)
	}
	return nil
}

// Copy reads the file at from and Puts it under to.
func (d *LocalDisk) Copy(ctx context.Context, from, to string) error {
	if err := checkKey(from); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(d.root, filepath.FromSlash(from)))
	if err != nil {
		return fmt.Errorf("storage: copy %s: %w", from, err)
	}
	defer f.Close()
	return d.Put(ctx, to, f)
}

func (d *LocalDisk) Delete(_ context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	err := os.Remove(filepath.Join(d.root, filepath.FromSlash(key)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("storage: delete %s: %w", key, err)
	}
	return nil
}

func (d *LocalDisk) URL(key string) string { return d.baseURL + "/" + path.Clean(key) }

// Handler serves the stored files, to be mounted at baseURL with the prefix stripped
// (http.StripPrefix). It never lists directories, and lets browsers cache files for a year:
// keys contain a random part and a file is never changed after upload.
func (d *LocalDisk) Handler() http.Handler {
	files := http.FileServerFS(filesOnly{os.DirFS(d.root)})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
}

// filesOnly hides directories and temporary upload files: opening one is "not found", so the
// file server answers 404 instead of a listing.
type filesOnly struct{ fsys fs.FS }

func (f filesOnly) Open(name string) (fs.File, error) {
	if strings.HasPrefix(path.Base(name), ".") && name != "." {
		return nil, fs.ErrNotExist
	}
	file, err := f.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		_ = file.Close()
		return nil, fs.ErrNotExist
	}
	return file, nil
}
