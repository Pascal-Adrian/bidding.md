package user

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/imageproc/imagetest"
)

// fakeAccountRepo records the account operations; only what the tests below need.
type fakeAccountRepo struct {
	AccountRepository // other methods unused here: calling one panics

	user        User
	avatar      string
	obligations ObligationsError
	deleted     bool
	newHash     string
	keptToken   []byte
}

func (r *fakeAccountRepo) UserByID(context.Context, string) (User, error) {
	u := r.user
	u.AvatarKey = r.avatar
	return u, nil
}

func (r *fakeAccountRepo) SetAvatarKey(_ context.Context, _, key string) (string, error) {
	prev := r.avatar
	r.avatar = key
	return prev, nil
}

func (r *fakeAccountRepo) ChangePassword(_ context.Context, _, hash string, keep []byte) error {
	r.newHash, r.keptToken = hash, keep
	return nil
}

func (r *fakeAccountRepo) Obligations(context.Context, string) (ObligationsError, error) {
	return r.obligations, nil
}

func (r *fakeAccountRepo) DeleteAccount(context.Context, string, time.Time) (string, error) {
	r.deleted = true
	return r.avatar, nil
}

// memStore is an in-memory storage.Storage.
type memStore struct{ files map[string][]byte }

func (s *memStore) Put(_ context.Context, key string, r io.Reader) error {
	b, err := io.ReadAll(r)
	s.files[key] = b
	return err
}
func (s *memStore) Copy(_ context.Context, from, to string) error {
	s.files[to] = s.files[from]
	return nil
}
func (s *memStore) Delete(_ context.Context, key string) error { delete(s.files, key); return nil }
func (s *memStore) URL(key string) string                      { return "/media/" + key }

func newAccountTest(t *testing.T) (*AccountService, *fakeAccountRepo, *memStore, User) {
	t.Helper()
	users, _, _ := newTestService(nil)
	u := User{ID: "u1", PasswordHash: hashPassword("correct horse battery", cheapParams)}
	repo := &fakeAccountRepo{user: u}
	store := &memStore{files: map[string][]byte{}}
	return NewAccountService(users, repo, store), repo, store, u
}

func TestChangePassword(t *testing.T) {
	acc, repo, _, u := newAccountTest(t)
	ctx := context.Background()

	err := acc.ChangePassword(ctx, u, "tok", ChangePasswordRequest{CurrentPassword: "wrong one!!", NewPassword: "a new long password"})
	if !errors.Is(err, ErrWrongPassword) || repo.newHash != "" {
		t.Fatalf("wrong current password: err = %v, stored %q; want ErrWrongPassword, nothing stored", err, repo.newHash)
	}
	var verr ValidationError
	if err := acc.ChangePassword(ctx, u, "tok", ChangePasswordRequest{CurrentPassword: "correct horse battery", NewPassword: "short"}); !errors.As(err, &verr) || verr["newPassword"] == "" {
		t.Fatalf("short new password: err = %v, want a newPassword error", err)
	}
	if err := acc.ChangePassword(ctx, u, "tok", ChangePasswordRequest{CurrentPassword: "correct horse battery", NewPassword: "a new long password"}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := verifyPassword("a new long password", repo.newHash); !ok {
		t.Error("the stored hash doesn't match the new password")
	}
	if !bytes.Equal(repo.keptToken, hashToken("tok")) {
		t.Error("this device's session isn't the one kept")
	}
}

func TestDeleteAccount(t *testing.T) {
	tests := []struct {
		name        string
		password    string
		obligations ObligationsError
		wantErr     error // nil, ErrWrongPassword; obligations are checked with errors.As
		wantDeleted bool
	}{
		{name: "deleted", password: "correct horse battery", wantDeleted: true},
		{name: "wrong password", password: "nope nope", wantErr: ErrWrongPassword},
		{name: "a live listing blocks it", password: "correct horse battery", obligations: ObligationsError{Listings: 1}},
		{name: "a leading bid blocks it", password: "correct horse battery", obligations: ObligationsError{LeadingBids: 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			acc, repo, store, u := newAccountTest(t)
			repo.obligations = tt.obligations
			repo.avatar = "avatars/u1/a.jpg"
			store.files[repo.avatar] = []byte("jpeg")

			err := acc.DeleteAccount(context.Background(), u, tt.password)
			var oerr *ObligationsError
			switch {
			case tt.obligations != (ObligationsError{}):
				if !errors.As(err, &oerr) || *oerr != tt.obligations {
					t.Errorf("err = %v, want the obligations %+v", err, tt.obligations)
				}
			case !errors.Is(err, tt.wantErr):
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if repo.deleted != tt.wantDeleted {
				t.Errorf("deleted = %v, want %v", repo.deleted, tt.wantDeleted)
			}
			if _, kept := store.files["avatars/u1/a.jpg"]; kept == tt.wantDeleted {
				t.Errorf("profile photo kept = %v after deleted = %v", kept, tt.wantDeleted)
			}
		})
	}
}

func TestSetAvatar(t *testing.T) {
	acc, repo, store, _ := newAccountTest(t)
	ctx := context.Background()

	img := imagetest.WithSegments(imagetest.JPEG(t, 400, 300), imagetest.CommentSegment(imagetest.Secret))
	u, err := acc.SetAvatar(ctx, "u1", img)
	if err != nil {
		t.Fatal(err)
	}
	first := repo.avatar
	if !strings.HasPrefix(first, "avatars/u1/") || acc.AvatarURL(u.AvatarKey) != "/media/"+first {
		t.Fatalf("key %q, URL %q", first, acc.AvatarURL(u.AvatarKey))
	}
	if bytes.Contains(store.files[first], []byte(imagetest.Secret)) {
		t.Error("the stored photo still has its metadata")
	}

	// A new photo replaces the old file; removing it deletes the file.
	if _, err := acc.SetAvatar(ctx, "u1", imagetest.PNG(t, 300, 300)); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.files[first]; ok {
		t.Error("the old photo wasn't deleted")
	}
	if _, err := acc.RemoveAvatar(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if repo.avatar != "" || len(store.files) != 0 {
		t.Errorf("after remove: key %q, files %d", repo.avatar, len(store.files))
	}

	var verr ValidationError
	if _, err := acc.SetAvatar(ctx, "u1", imagetest.PNG(t, 100, 100)); !errors.As(err, &verr) || verr["photo"] == "" {
		t.Errorf("too small: err = %v, want a photo error", err)
	}
	if _, err := acc.SetAvatar(ctx, "u1", []byte("not an image")); !errors.As(err, &verr) {
		t.Errorf("not an image: err = %v, want a validation error", err)
	}
}

func TestDescribeDevice(t *testing.T) {
	tests := []struct{ ua, browser, os, kind string }{
		{"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.6778.86 Mobile Safari/537.36",
			"Chrome 131", "Android 14", "mobile"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15",
			"Safari 18", "macOS 10", "desktop"},
		{"", "", "", ""},
	}
	for _, tt := range tests {
		b, o, k := describeDevice(tt.ua)
		if b != tt.browser || o != tt.os || k != tt.kind {
			t.Errorf("describeDevice(%.40q) = %q, %q, %q; want %q, %q, %q", tt.ua, b, o, k, tt.browser, tt.os, tt.kind)
		}
	}
}

func TestProfileRequestValidate(t *testing.T) {
	if err := (ProfileRequest{DisplayName: "Adrian", City: "Chișinău"}).Validate(); err != nil {
		t.Errorf("valid profile: %v", err)
	}
	var verr ValidationError
	err := ProfileRequest{DisplayName: strings.Repeat("a", maxProfileText+1), City: "x\ny"}.Validate()
	if !errors.As(err, &verr) || verr["displayName"] == "" || verr["city"] == "" {
		t.Errorf("err = %v, want displayName and city errors", err)
	}
}
