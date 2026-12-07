package catalog

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

const secret = "GPS 47.0105N 28.8638E SERIAL-123" // stands in for private metadata

// exifSegment returns an APP1 EXIF segment whose first IFD holds the Orientation tag, with
// secret appended inside the segment like real GPS data would be.
func exifSegment(order binary.AppendByteOrder, orientation uint16) []byte {
	var tiff []byte
	if order.String() == "LittleEndian" {
		tiff = append(tiff, "II"...)
	} else {
		tiff = append(tiff, "MM"...)
	}
	tiff = order.AppendUint16(tiff, 42)
	tiff = order.AppendUint32(tiff, 8)      // IFD0 right after the header
	tiff = order.AppendUint16(tiff, 2)      // two entries
	tiff = order.AppendUint16(tiff, 0x010F) // Make (ASCII), skipped by the parser
	tiff = order.AppendUint16(tiff, 2)
	tiff = order.AppendUint32(tiff, 4)
	tiff = append(tiff, "Cam\x00"...)
	tiff = order.AppendUint16(tiff, 0x0112)      // Orientation
	tiff = order.AppendUint16(tiff, 3)           // SHORT
	tiff = order.AppendUint32(tiff, 1)           // one value
	tiff = order.AppendUint16(tiff, orientation) // stored in the first 2 bytes
	tiff = append(tiff, 0, 0)
	tiff = order.AppendUint32(tiff, 0) // no next IFD
	tiff = append(tiff, secret...)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(payload)+2))
	return append(seg, payload...)
}

// withSegments inserts segments right after a JPEG's SOI marker.
func withSegments(jpg []byte, segments ...[]byte) []byte {
	out := append([]byte{}, jpg[:2]...)
	for _, s := range segments {
		out = append(out, s...)
	}
	return append(out, jpg[2:]...)
}

func commentSegment(text string) []byte {
	seg := []byte{0xFF, 0xFE}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(text)+2))
	return append(seg, text...)
}

// markedJPEG is a w×h blue image with a red 100×100 square in its top-left corner.
func markedJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{0, 0, 255, 255}
			if x < 100 && y < 100 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func isRed(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return r > 0xC000 && g < 0x4000 && b < 0x4000
}

func TestJPEGOrientation(t *testing.T) {
	base := testJPEG(t, 640, 480)
	tests := []struct {
		name string
		data []byte
		want int
	}{
		{"no EXIF", base, 1},
		{"big-endian 6", withSegments(base, exifSegment(binary.BigEndian, 6)), 6},
		{"little-endian 8", withSegments(base, exifSegment(binary.LittleEndian, 8)), 8},
		{"after a comment", withSegments(base, commentSegment("hi"), exifSegment(binary.BigEndian, 3)), 3},
		{"out of range", withSegments(base, exifSegment(binary.BigEndian, 9)), 1},
		{"not a JPEG", []byte("\x89PNG\r\n\x1a\n"), 1},
		{"empty", nil, 1},
	}
	for _, tt := range tests {
		if got := jpegOrientation(tt.data); got != tt.want {
			t.Errorf("%s: jpegOrientation = %d, want %d", tt.name, got, tt.want)
		}
	}
}

// TestJPEGOrientationDamaged feeds every truncation and a few corruptions of a real header:
// the bytes come from clients, so the parser must never panic or read out of bounds.
func TestJPEGOrientationDamaged(t *testing.T) {
	data := withSegments(testJPEG(t, 640, 480), exifSegment(binary.LittleEndian, 6))
	for n := range len(data) {
		jpegOrientation(data[:n])
	}
	for i := 2; i < 120; i++ {
		for _, v := range []byte{0x00, 0xFF, 0x7F} {
			bad := append([]byte{}, data...)
			bad[i] = v
			jpegOrientation(bad)
		}
	}
}

func TestCleanImageOrientation(t *testing.T) {
	const w, h = 640, 480
	tests := []struct {
		orientation  uint16
		wantW, wantH int
		redX, redY   int // a point inside the red square after turning
	}{
		{1, 640, 480, 50, 50},   // top-left stays
		{3, 640, 480, 589, 429}, // upside down: bottom-right
		{6, 480, 640, 429, 50},  // quarter turn clockwise: top-right
		{8, 480, 640, 50, 589},  // anticlockwise: bottom-left
		{2, 640, 480, 589, 50},  // mirrored: top-right
	}
	for _, tt := range tests {
		data := withSegments(markedJPEG(t, w, h), exifSegment(binary.BigEndian, tt.orientation))
		info, err := checkImage(data)
		if err != nil {
			t.Fatal(err)
		}
		cleaned, info, err := cleanImage(data, info)
		if err != nil {
			t.Fatalf("orientation %d: %v", tt.orientation, err)
		}
		img, err := jpeg.Decode(bytes.NewReader(cleaned))
		if err != nil {
			t.Fatal(err)
		}
		b := img.Bounds()
		if b.Dx() != tt.wantW || b.Dy() != tt.wantH || info.width != tt.wantW || info.height != tt.wantH {
			t.Errorf("orientation %d: size %dx%d (info %dx%d), want %dx%d",
				tt.orientation, b.Dx(), b.Dy(), info.width, info.height, tt.wantW, tt.wantH)
		}
		if !isRed(img.At(tt.redX, tt.redY)) {
			t.Errorf("orientation %d: pixel (%d,%d) = %v, want red", tt.orientation, tt.redX, tt.redY, img.At(tt.redX, tt.redY))
		}
		if jpegOrientation(cleaned) != 1 {
			t.Errorf("orientation %d: cleaned file still has an Orientation tag", tt.orientation)
		}
	}
}

// TestOrientKeepsType turns greyscale and CMYK images (the JPEG decoder's other types) and
// checks every pixel against orientPoint, and that the image type stays the same.
func TestOrientKeepsType(t *testing.T) {
	const w, h = 3, 2
	gray := image.NewGray(image.Rect(10, 10, 10+w, 10+h)) // not at (0, 0), like a sub-image
	cmyk := image.NewCMYK(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8(10*y + x + 1)
			gray.SetGray(10+x, 10+y, color.Gray{Y: v})
			cmyk.SetCMYK(x, y, color.CMYK{C: v, M: v + 1, Y: v + 2, K: v + 3})
		}
	}
	for o := 2; o <= 8; o++ {
		for _, src := range []image.Image{gray, cmyk} {
			dst := orient(src, o)
			if fmt.Sprintf("%T", dst) != fmt.Sprintf("%T", src) {
				t.Fatalf("orientation %d: %T became %T", o, src, dst)
			}
			b := src.Bounds()
			for y := range h {
				for x := range w {
					dx, dy := orientPoint(o, x, y, w, h)
					if got, want := dst.At(dx, dy), src.At(b.Min.X+x, b.Min.Y+y); got != want {
						t.Errorf("orientation %d, %T: pixel (%d,%d) → (%d,%d) = %v, want %v", o, src, x, y, dx, dy, got, want)
					}
				}
			}
		}
	}
}

func TestCleanImageStripsMetadata(t *testing.T) {
	jpg := withSegments(testJPEG(t, 640, 480), exifSegment(binary.BigEndian, 1), commentSegment(secret))
	jpg = append(jpg, secret...) // bytes hidden after the end-of-image marker

	pngData := testPNG(t, 640, 480)
	// Insert a tEXt chunk after IHDR (8-byte signature + 25-byte IHDR chunk).
	text := append([]byte("Comment\x00"), secret...)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(text)))
	chunk = append(chunk, "tEXt"...)
	chunk = append(chunk, text...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(append([]byte("tEXt"), text...)))
	pngWithText := append(append(append([]byte{}, pngData[:33]...), chunk...), pngData[33:]...)
	if _, err := png.Decode(bytes.NewReader(pngWithText)); err != nil {
		t.Fatalf("test PNG is broken: %v", err)
	}

	for name, data := range map[string][]byte{"JPEG": jpg, "PNG": pngWithText} {
		if !bytes.Contains(data, []byte(secret)) {
			t.Fatalf("%s: test input has no metadata", name)
		}
		info, err := checkImage(data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		cleaned, cleanedInfo, err := cleanImage(data, info)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Contains(cleaned, []byte(secret)) || bytes.Contains(cleaned, []byte("Exif")) || bytes.Contains(cleaned, []byte("tEXt")) {
			t.Errorf("%s: metadata survived cleaning", name)
		}
		if cleanedInfo.contentType != info.contentType {
			t.Errorf("%s: content type changed to %s", name, cleanedInfo.contentType)
		}
	}
}
