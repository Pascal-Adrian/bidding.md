package catalog

import (
	"crypto/rand"
	"errors"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/imageproc"
)

// Photo rules.
const (
	MinPhotos      = 5  // a listing needs this many photos to be submitted for review
	MaxPhotos      = 30 // per listing
	MaxPhotoBytes  = 10 << 20
	minPhotoSide   = 480        // shorter side, in pixels
	maxPhotoPixels = 30_000_000 // width × height

	// maxCleaning is how many photos are decoded at the same time. A decoded photo takes at
	// most maxDecodedBytes (90 MB), and turning a JPEG upright copies it once more, so this
	// caps the memory uploads can use at about 360 MB.
	maxCleaning = 2

	// maxDecodedBytes bounds the memory one decoded photo takes while it is cleaned: a 30 MP
	// JPEG (3 bytes per pixel at most), a 22 MP 8-bit RGBA PNG or an 11 MP 16-bit one. A small
	// file can decode to a lot of pixels, so the limit is on the decoded size, not the file.
	maxDecodedBytes = 90_000_000
)

// Photo is one picture of a listing. The file lives in Storage under Key.
type Photo struct {
	ID          string
	ListingID   string
	Key         string // storage key, e.g. "listings/<listing id>/<random>.jpg"
	URL         string // filled by the service from Storage
	Position    int    // 0 = main photo
	ContentType string // image/jpeg or image/png
	Width       int
	Height      int
	SizeBytes   int
}

// photoLimits are listing photos' limits for imageproc.
var photoLimits = imageproc.Limits{
	MaxBytes: MaxPhotoBytes, MinSide: minPhotoSide, MaxPixels: maxPhotoPixels, MaxDecodedBytes: maxDecodedBytes,
}

// checkImage is imageproc.Check with listing photos' limits; a refused image is a
// ValidationError on the photo field.
func checkImage(data []byte) (imageproc.Info, error) {
	info, err := imageproc.Check(data, photoLimits)
	return info, asPhotoError(err)
}

// cleanImage strips the photo's metadata (imageproc.Clean).
func cleanImage(data []byte, info imageproc.Info) ([]byte, imageproc.Info, error) {
	cleaned, info, err := imageproc.Clean(data, info)
	return cleaned, info, asPhotoError(err)
}

func asPhotoError(err error) error {
	var invalid *imageproc.InvalidError
	if errors.As(err, &invalid) {
		return ValidationError{"photo": invalid.Reason}
	}
	return err
}

// photoKey returns a new storage key for a listing's photo. The random part makes keys
// unguessable and never reused, so files can be cached forever.
func photoKey(listingID, ext string) string {
	return "listings/" + listingID + "/" + rand.Text() + ext
}
