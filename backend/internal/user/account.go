package user

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mileusna/useragent"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/imageproc"
	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/storage"
)

// My account (Settings): profile, profile photo, notification switches, password, signed-in
// devices, deleting the account, and the watchlist. AccountService builds on Service (sessions,
// password hashing) with its own repository, so the login code and its tests stay as they are.

// Profile photo limits: smaller than listing photos, and square-ish crops are fine.
var avatarLimits = imageproc.Limits{MaxBytes: 5 << 20, MinSide: 200, MaxPixels: 30_000_000, MaxDecodedBytes: 90_000_000}

const maxProfileText = 60 // display name and city, in characters

var (
	// ErrWrongPassword: the current password given to change the password or delete the
	// account doesn't match.
	ErrWrongPassword = errors.New("user: wrong password")
	// ErrNotWatchable: only approved listings (with an auction now or soon) can be watched.
	ErrNotWatchable = errors.New("user: listing can't be watched")
)

// ObligationsError refuses to delete an account that still has something running: listings in
// review or at auction, high bids on running auctions, deals in progress.
type ObligationsError struct {
	Listings, LeadingBids, Deals int
}

// Any reports whether anything still blocks the deletion.
func (e *ObligationsError) Any() bool {
	return e.Listings > 0 || e.LeadingBids > 0 || e.Deals > 0
}

func (e *ObligationsError) Error() string {
	return fmt.Sprintf("user: account has %d listings, %d leading bids and %d deals in progress", e.Listings, e.LeadingBids, e.Deals)
}

// DeviceSession is one signed-in browser as Settings shows it.
type DeviceSession struct {
	ID         string
	Browser    string // "Chrome 131"; "" if unknown
	OS         string // "Android 14"; "" if unknown
	Kind       string // "mobile", "tablet", "desktop" or "" (unknown)
	IP         string
	CreatedAt  time.Time
	LastSeenAt time.Time
	Current    bool // the session of this request
}

// AccountRepository stores what Settings changes. PostgresRepository implements it.
type AccountRepository interface {
	UserByID(ctx context.Context, id string) (User, error)
	UpdateProfile(ctx context.Context, id, displayName, city string) (User, error)
	// SetAvatarKey stores the profile photo's key and returns the previous one ("" = none).
	SetAvatarKey(ctx context.Context, id, key string) (previous string, err error)
	UpdateNotificationPrefs(ctx context.Context, id string, p NotificationPrefs) (User, error)
	// ChangePassword stores the hash and deletes every session but keepTokenHash's.
	ChangePassword(ctx context.Context, id, passwordHash string, keepTokenHash []byte) error
	// Sessions lists the user's valid sessions (raw user agent in Browser), current first.
	Sessions(ctx context.Context, userID string, currentTokenHash []byte, now time.Time) ([]DeviceSession, error)
	// DeleteSessionByID signs one device out; ErrNotFound if it isn't the user's.
	DeleteSessionByID(ctx context.Context, userID, sessionID string) error
	DeleteOtherSessions(ctx context.Context, userID string, keepTokenHash []byte) (int64, error)
	// DeleteAccount anonymizes the user and returns the profile photo key to delete. In the same
	// transaction it first locks the user and counts what is still running: anything there →
	// *ObligationsError and nothing changes.

	DeleteAccount(ctx context.Context, id string, now time.Time) (avatarKey string, err error)
	// Watch adds an approved listing to the user's watchlist (ErrNotWatchable otherwise).
	Watch(ctx context.Context, userID, listingID string) error
	Unwatch(ctx context.Context, userID, listingID string) error
}

// AccountService runs My account.
type AccountService struct {
	users *Service
	repo  AccountRepository
	store storage.Storage
}

// NewAccountService returns the account service; store keeps profile photos.
func NewAccountService(users *Service, repo AccountRepository, store storage.Storage) *AccountService {
	return &AccountService{users: users, repo: repo, store: store}
}

// AvatarURL is where browsers fetch a profile photo ("" for none).
func (a *AccountService) AvatarURL(key string) string {
	if key == "" {
		return ""
	}
	return a.store.URL(key)
}

// ProfileRequest is the body of PATCH /api/me/profile.
type ProfileRequest struct {
	DisplayName string `json:"displayName"`
	City        string `json:"city"`
}

// Validate checks the request without changing it; the service trims the values.
func (r ProfileRequest) Validate() error {
	errs := ValidationError{}
	for field, v := range map[string]string{"displayName": r.DisplayName, "city": r.City} {
		switch v = strings.TrimSpace(v); {
		case utf8.RuneCountInString(v) > maxProfileText:
			errs[field] = fmt.Sprintf("must be at most %d characters", maxProfileText)
		case strings.IndexFunc(v, unicode.IsControl) >= 0:
			errs[field] = "must not contain control characters"
		}
	}
	return errs.orNil()
}

// UpdateProfile sets the display name and city.
func (a *AccountService) UpdateProfile(ctx context.Context, userID string, req ProfileRequest) (User, error) {
	if err := req.Validate(); err != nil {
		return User{}, err
	}
	return a.repo.UpdateProfile(ctx, userID, strings.TrimSpace(req.DisplayName), strings.TrimSpace(req.City))
}

// SetAvatar stores a new profile photo, re-encoded without its metadata like listing photos,
// and deletes the previous one.
func (a *AccountService) SetAvatar(ctx context.Context, userID string, data []byte) (User, error) {
	info, err := imageproc.Check(data, avatarLimits)
	if err == nil {
		// The same process-wide slots as listing photos: only imageproc.MaxConcurrent decodes at once.
		data, info, err = imageproc.CleanLimited(ctx, data, info)
	}
	var invalid *imageproc.InvalidError
	if errors.As(err, &invalid) {
		return User{}, ValidationError{"photo": invalid.Reason}
	}
	if err != nil {
		return User{}, err
	}
	key := "avatars/" + userID + "/" + rand.Text() + info.Ext
	if err := a.store.Put(ctx, key, bytes.NewReader(data)); err != nil {
		return User{}, fmt.Errorf("user: store avatar: %w", err)
	}
	return a.replaceAvatar(ctx, userID, key)
}

// RemoveAvatar deletes the profile photo.
func (a *AccountService) RemoveAvatar(ctx context.Context, userID string) (User, error) {
	return a.replaceAvatar(ctx, userID, "")
}

func (a *AccountService) replaceAvatar(ctx context.Context, userID, key string) (User, error) {
	previous, err := a.repo.SetAvatarKey(ctx, userID, key)
	if err != nil {
		if key != "" {
			_ = a.store.Delete(ctx, key)
		}
		return User{}, err
	}
	if previous != "" {
		if err := a.store.Delete(ctx, previous); err != nil {
			a.users.logger.WarnContext(ctx, "delete old avatar", "key", previous, "err", err)
		}
	}
	return a.repo.UserByID(ctx, userID)
}

// UpdateNotificationPrefs sets the four switches.
func (a *AccountService) UpdateNotificationPrefs(ctx context.Context, userID string, p NotificationPrefs) (User, error) {
	return a.repo.UpdateNotificationPrefs(ctx, userID, p)
}

// ChangePasswordRequest is the body of POST /api/me/password.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (r ChangePasswordRequest) Validate() error {
	errs := ValidationError{}
	if r.CurrentPassword == "" {
		errs["currentPassword"] = "is required"
	}
	if msg := checkNewPassword(r.NewPassword); msg != "" {
		errs["newPassword"] = msg
	}
	return errs.orNil()
}

// ChangePassword checks the current password, stores the new one and signs out every other
// device (whoever knew the old password is logged out; this browser stays logged in).
func (a *AccountService) ChangePassword(ctx context.Context, u User, token string, req ChangePasswordRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}
	if err := a.checkPassword(u, req.CurrentPassword); err != nil {
		return err
	}
	return a.repo.ChangePassword(ctx, u.ID, hashPassword(req.NewPassword, a.users.hashParams), hashToken(token))
}

// checkPassword is ErrWrongPassword unless password is u's.
func (a *AccountService) checkPassword(u User, password string) error {
	ok, err := verifyPassword(password, u.PasswordHash)
	if err != nil {
		return fmt.Errorf("user: verify password of %s: %w", u.ID, err)
	}
	if !ok {
		return ErrWrongPassword
	}
	return nil
}

// Sessions lists the user's signed-in devices, the current one first, with readable names.
func (a *AccountService) Sessions(ctx context.Context, userID, token string) ([]DeviceSession, error) {
	sessions, err := a.repo.Sessions(ctx, userID, hashToken(token), a.users.now())
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		sessions[i].Browser, sessions[i].OS, sessions[i].Kind = describeDevice(sessions[i].Browser)
	}
	return sessions, nil
}

// describeDevice names the browser, system and kind of device behind a User-Agent header.
// Only for display: the header is whatever the client sent.
func describeDevice(header string) (browser, system, kind string) {
	if header == "" {
		return "", "", ""
	}
	ua := useragent.Parse(header)
	browser = strings.TrimSpace(ua.Name + " " + majorVersion(ua.Version))
	system = strings.TrimSpace(ua.OS + " " + majorVersion(ua.OSVersion))
	switch {
	case ua.Tablet:
		kind = "tablet"
	case ua.Mobile:
		kind = "mobile"
	case ua.Desktop:
		kind = "desktop"
	}
	return browser, system, kind
}

// majorVersion keeps "131" of "131.0.6778.86".
func majorVersion(v string) string {
	major, _, _ := strings.Cut(v, ".")
	return major
}

// SignOut signs one of the user's devices out.
func (a *AccountService) SignOut(ctx context.Context, userID, sessionID string) error {
	return a.repo.DeleteSessionByID(ctx, userID, sessionID)
}

// SignOutOthers signs out every device but this one and returns how many.
func (a *AccountService) SignOutOthers(ctx context.Context, userID, token string) (int64, error) {
	return a.repo.DeleteOtherSessions(ctx, userID, hashToken(token))
}

// DeleteAccount checks the password, then removes the account's personal data and login if
// nothing is running (the repository checks that atomically: *ObligationsError otherwise). Listings, bids and finished deals stay, without a name on them.
func (a *AccountService) DeleteAccount(ctx context.Context, u User, password string) error {
	if password == "" {
		return ValidationError{"password": "is required"}
	}
	if err := a.checkPassword(u, password); err != nil {
		return err
	}
	avatar, err := a.repo.DeleteAccount(ctx, u.ID, a.users.now())
	if err != nil {
		return err
	}
	if avatar != "" {
		if err := a.store.Delete(ctx, avatar); err != nil {
			a.users.logger.WarnContext(ctx, "delete avatar of deleted account", "key", avatar, "err", err)
		}
	}
	return nil
}

// Watch adds a listing's auction to the user's watchlist; watching twice is fine.
func (a *AccountService) Watch(ctx context.Context, userID, listingID string) error {
	return a.repo.Watch(ctx, userID, listingID)
}

// Unwatch removes it; unwatching one that isn't watched is fine.
func (a *AccountService) Unwatch(ctx context.Context, userID, listingID string) error {
	return a.repo.Unwatch(ctx, userID, listingID)
}
