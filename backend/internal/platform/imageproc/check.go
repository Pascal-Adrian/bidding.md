// Package imageproc checks uploaded photos and re-encodes them without their metadata. It is
// shared by listing photos (catalog) and profile photos (user); each caller passes its own Limits.
package imageproc

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // registers the JPEG decoder for image.DecodeConfig
	_ "image/png"  // registers the PNG decoder
	"net/http"
)

// Limits are what a caller accepts.
type Limits struct {
	MaxBytes  int // file size
	MinSide   int // shorter side, in pixels
	MaxPixels int // width × height
	// MaxDecodedBytes bounds the memory one decoded image takes while it is cleaned. A small
	// file can decode to a lot of pixels, so the limit is on the decoded size, not the file.
	MaxDecodedBytes int
}

// Info is what Check learned about an upload (and Clean about its result).
type Info struct {
	ContentType string // image/jpeg or image/png
	Ext         string // .jpg or .png
	Width       int
	Height      int
}

// InvalidError means the upload is not an image the caller accepts. Reason is a short phrase
// for the user ("must be a JPEG or PNG image"); callers turn it into their validation error.
type InvalidError struct{ Reason string }

func (e *InvalidError) Error() string { return "imageproc: image " + e.Reason }

// Check accepts JPEG and PNG images within the limits. It looks at the bytes, never at the
// file name or the client's Content-Type, and reads only the image header (DecodeConfig), so
// a huge image can't make the server allocate its pixels.
func Check(data []byte, l Limits) (Info, error) {
	invalid := func(reason string) (Info, error) { return Info{}, &InvalidError{Reason: reason} }

	if len(data) == 0 {
		return invalid("is empty")
	}
	if len(data) > l.MaxBytes {
		return invalid(fmt.Sprintf("must be at most %d MB", l.MaxBytes>>20))
	}
	var info Info
	switch info.ContentType = http.DetectContentType(data); info.ContentType {
	case "image/jpeg":
		info.Ext = ".jpg"
	case "image/png":
		info.Ext = ".png"
	default:
		return invalid("must be a JPEG or PNG image")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || "image/"+format != info.ContentType {
		return invalid("is not a readable JPEG or PNG image")
	}
	info.Width, info.Height = cfg.Width, cfg.Height
	if min(info.Width, info.Height) < l.MinSide {
		return invalid(fmt.Sprintf("must be at least %d pixels on the shorter side", l.MinSide))
	}
	pixels := info.Width * info.Height
	if pixels > l.MaxPixels || pixels*decodedBytesPerPixel(cfg.ColorModel) > l.MaxDecodedBytes {
		return invalid("is too large in pixels")
	}
	return info, nil
}

// decodedBytesPerPixel is how many bytes image.Decode will use per pixel for an image with
// this colour model (from DecodeConfig). JPEG is counted at 3 bytes (no chroma subsampling),
// the most it can take; an unknown model gets the largest size.
func decodedBytesPerPixel(m color.Model) int {
	if _, ok := m.(color.Palette); ok { // checked first: a Palette is a slice, so == can't be used on it
		return 1
	}
	switch m {
	case color.GrayModel:
		return 1
	case color.Gray16Model:
		return 2
	case color.YCbCrModel:
		return 3
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel:
		return 4
	}
	return 8 // color.RGBA64Model, color.NRGBA64Model
}
