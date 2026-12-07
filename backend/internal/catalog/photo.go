package catalog

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"image"
	_ "image/jpeg" // registers the JPEG decoder for image.DecodeConfig
	_ "image/png"  // registers the PNG decoder
	"net/http"
)

// Photo rules.
const (
	MinPhotos      = 5  // a listing needs this many photos to be submitted for review
	MaxPhotos      = 30 // per listing
	MaxPhotoBytes  = 10 << 20
	minPhotoSide   = 480        // shorter side, in pixels
	maxPhotoPixels = 30_000_000 // width × height; bounds the memory needed to clean a photo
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

// imageInfo is what checkImage learned about an upload.
type imageInfo struct {
	contentType string
	ext         string
	width       int
	height      int
}

// checkImage accepts JPEG and PNG photos of a sensible size. It looks at the bytes, never at
// the file name or the client's Content-Type, and reads only the image header (DecodeConfig),
// so a huge image can't make the server allocate its pixels.
func checkImage(data []byte) (imageInfo, error) {
	invalid := func(msg string) (imageInfo, error) { return imageInfo{}, ValidationError{"photo": msg} }

	if len(data) == 0 {
		return invalid("is empty")
	}
	if len(data) > MaxPhotoBytes {
		return invalid(fmt.Sprintf("must be at most %d MB", MaxPhotoBytes>>20))
	}
	var info imageInfo
	switch info.contentType = http.DetectContentType(data); info.contentType {
	case "image/jpeg":
		info.ext = ".jpg"
	case "image/png":
		info.ext = ".png"
	default:
		return invalid("must be a JPEG or PNG image")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != info.contentType {
		return invalid("is not a readable JPEG or PNG image")
	}
	info.width, info.height = cfg.Width, cfg.Height
	if min(info.width, info.height) < minPhotoSide {
		return invalid(fmt.Sprintf("must be at least %d pixels on the shorter side", minPhotoSide))
	}
	if info.width*info.height > maxPhotoPixels {
		return invalid("is too large in pixels")
	}
	return info, nil
}

// photoKey returns a new storage key for a listing's photo. The random part makes keys
// unguessable and never reused, so files can be cached forever.
func photoKey(listingID, ext string) string {
	return "listings/" + listingID + "/" + rand.Text() + ext
}
