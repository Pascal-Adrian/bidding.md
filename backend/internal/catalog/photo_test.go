package catalog

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// testPNG and testJPEG return small real images of the given size.
func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pngHeader returns only a PNG's signature and IHDR chunk: enough for DecodeConfig, so a test
// can describe a huge image without allocating it.
func pngHeader(w, h int, bitDepth, colorType byte) []byte {
	ihdr := binary.BigEndian.AppendUint32([]byte("IHDR"), uint32(w))
	ihdr = binary.BigEndian.AppendUint32(ihdr, uint32(h))
	ihdr = append(ihdr, bitDepth, colorType, 0, 0, 0) // compression, filter, interlace
	data := []byte("\x89PNG\r\n\x1a\n")
	data = binary.BigEndian.AppendUint32(data, uint32(len(ihdr)-4))
	data = append(data, ihdr...)
	return binary.BigEndian.AppendUint32(data, crc32.ChecksumIEEE(ihdr))
}

func TestCheckImage(t *testing.T) {
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	// A PNG signature followed by garbage: sniffed as PNG, but not readable.
	brokenPNG := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

	tests := []struct {
		name     string
		data     []byte
		wantType string // "" = must be rejected
		wantW    int
	}{
		{name: "PNG", data: testPNG(t, 800, 600), wantType: "image/png", wantW: 800},
		{name: "JPEG portrait", data: testJPEG(t, 480, 640), wantType: "image/jpeg", wantW: 480},
		{name: "too small", data: testJPEG(t, 640, 479)},
		{name: "GIF", data: gif},
		{name: "text", data: []byte("hello, I am not a photo")},
		{name: "empty", data: nil},
		{name: "broken PNG", data: brokenPNG},
		{name: "too many bytes", data: append(testJPEG(t, 640, 480), make([]byte, MaxPhotoBytes)...)},
		// 12 MP: 48 MB decoded at 8 bits per channel, 96 MB at 16 (over maxDecodedBytes).
		{name: "12 MP 8-bit RGBA PNG", data: pngHeader(4000, 3000, 8, 6), wantType: "image/png", wantW: 4000},
		{name: "12 MP 16-bit RGBA PNG", data: pngHeader(4000, 3000, 16, 6)},
		{name: "over the pixel limit", data: pngHeader(8000, 4000, 8, 0)}, // 32 MP greyscale
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := checkImage(tt.data)
			if tt.wantType == "" {
				var verr ValidationError
				if !errors.As(err, &verr) || verr["photo"] == "" {
					t.Errorf("error = %v, want a ValidationError on photo", err)
				}
				return
			}
			if err != nil || info.ContentType != tt.wantType || info.Width != tt.wantW {
				t.Errorf("checkImage = %+v, %v; want %s, width %d", info, err, tt.wantType, tt.wantW)
			}
		})
	}
}

func TestPhotoKey(t *testing.T) {
	a, b := photoKey("L1", ".jpg"), photoKey("L1", ".jpg")
	if a == b {
		t.Error("two photo keys are equal; they must be random")
	}
	if !strings.HasPrefix(a, "listings/L1/") || !strings.HasSuffix(a, ".jpg") {
		t.Errorf("key = %q, want listings/L1/<random>.jpg", a)
	}
}
