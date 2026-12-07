package catalog

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
)

const (
	jpegQuality = 90 // re-encoding quality; visually lossless for photos

	// maxCleaning is how many photos are decoded at the same time. A decoded photo takes at
	// most maxDecodedBytes (90 MB), and turning a JPEG upright copies it once more, so this
	// caps the memory uploads can use at about 360 MB.
	maxCleaning = 2
)

// cleanImage decodes the photo and encodes it again. Only pixels survive, so every piece of
// metadata is dropped: EXIF (GPS position, camera serial number, date taken), XMP, IPTC,
// comments, colour profiles and PNG text chunks, plus anything hidden after the image data.
// A JPEG's EXIF Orientation is applied to the pixels first, so phone photos stay upright.
// info must come from checkImage, which has already limited the image size.
func cleanImage(data []byte, info imageInfo) ([]byte, imageInfo, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, info, ValidationError{"photo": "is not a readable JPEG or PNG image"}
	}

	var buf bytes.Buffer
	if info.contentType == "image/jpeg" {
		img = orient(img, jpegOrientation(data))
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality})
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil {
		return nil, info, fmt.Errorf("catalog: encode photo: %w", err)
	}

	b := img.Bounds()
	info.width, info.height = b.Dx(), b.Dy()
	return buf.Bytes(), info, nil
}

// jpegOrientation returns a JPEG's EXIF Orientation (1–8), or 1 (upright) when there is
// none or the metadata is damaged. It reads only the segments before the image data and
// checks every length against the buffer, because the bytes come from the client.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 { // SOI
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		switch {
		case marker == 0xFF: // fill byte before a marker
			i++
			continue
		case marker == 0xDA || marker == 0xD9: // start of image data, or end: no EXIF
			return 1
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // markers without a length
			i += 2
			continue
		}
		size := int(binary.BigEndian.Uint16(data[i+2:])) // includes its own 2 bytes
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		segment := data[i+4 : i+2+size]
		if marker == 0xE1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) { // APP1
			return exifOrientation(segment[6:])
		}
		i += 2 + size
	}
	return 1
}

// exifOrientation finds the Orientation tag (0x0112) in the first IFD of EXIF's TIFF
// structure: a byte-order mark ("II" little-endian, "MM" big-endian), the number 42, the
// IFD's offset, then 12-byte entries (tag, type, count, value).
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(tiff[2:]) != 42 {
		return 1
	}
	ifd := int(order.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 1
	}
	entries := int(order.Uint16(tiff[ifd:]))
	for k := range entries {
		e := ifd + 2 + 12*k
		if e+12 > len(tiff) {
			return 1
		}
		const tagOrientation, typeShort = 0x0112, 3
		if order.Uint16(tiff[e:]) == tagOrientation && order.Uint16(tiff[e+2:]) == typeShort {
			if o := int(order.Uint16(tiff[e+8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}

// orient returns img turned the way EXIF Orientation o says it should be displayed.
func orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dstRect := image.Rect(0, 0, w, h)
	if o >= 5 { // a quarter turn: width and height swap
		dstRect = image.Rect(0, 0, h, w)
	}

	// JPEG photos decode to *image.YCbCr: copy the samples directly into a full-resolution
	// (4:4:4) image, with no colour conversion.
	if src, ok := img.(*image.YCbCr); ok {
		dst := image.NewYCbCr(dstRect, image.YCbCrSubsampleRatio444)
		for sy := range h {
			for sx := range w {
				dx, dy := orientPoint(o, sx, sy, w, h)
				yi := src.YOffset(b.Min.X+sx, b.Min.Y+sy)
				ci := src.COffset(b.Min.X+sx, b.Min.Y+sy)
				di := dy*dst.YStride + dx // with 4:4:4, the chroma planes use the same layout
				dst.Y[di], dst.Cb[di], dst.Cr[di] = src.Y[yi], src.Cb[ci], src.Cr[ci]
			}
		}
		return dst
	}

	// Greyscale and CMYK JPEGs: move each pixel's bytes, keeping the image type (and size).
	switch src := img.(type) {
	case *image.Gray:
		dst := image.NewGray(dstRect)
		orientPix(o, w, h, 1, src.Pix[src.PixOffset(b.Min.X, b.Min.Y):], src.Stride, dst.Pix, dst.Stride)
		return dst
	case *image.CMYK:
		dst := image.NewCMYK(dstRect)
		orientPix(o, w, h, 4, src.Pix[src.PixOffset(b.Min.X, b.Min.Y):], src.Stride, dst.Pix, dst.Stride)
		return dst
	}

	// The JPEG decoder makes only the three types above; this is a slow, correct fallback.
	dst := image.NewRGBA(dstRect)
	for sy := range h {
		for sx := range w {
			dx, dy := orientPoint(o, sx, sy, w, h)
			dst.Set(dx, dy, img.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst
}

// orientPix copies a w×h image stored with bpp bytes per pixel (src from its top-left pixel,
// rows srcStride bytes apart) into dst, turned for orientation o.
func orientPix(o, w, h, bpp int, src []byte, srcStride int, dst []byte, dstStride int) {
	for sy := range h {
		row := src[sy*srcStride:]
		for sx := range w {
			dx, dy := orientPoint(o, sx, sy, w, h)
			copy(dst[dy*dstStride+dx*bpp:][:bpp], row[sx*bpp:][:bpp])
		}
	}
}

// orientPoint maps the pixel (sx, sy) of a w×h image to where it goes for orientation o.
func orientPoint(o, sx, sy, w, h int) (dx, dy int) {
	switch o {
	case 2: // mirrored left to right
		return w - 1 - sx, sy
	case 3: // upside down
		return w - 1 - sx, h - 1 - sy
	case 4: // mirrored top to bottom
		return sx, h - 1 - sy
	case 5: // mirrored along the top-left → bottom-right diagonal
		return sy, sx
	case 6: // needs a quarter turn clockwise (phone held upright)
		return h - 1 - sy, sx
	case 7: // mirrored along the other diagonal
		return h - 1 - sy, w - 1 - sx
	case 8: // needs a quarter turn anticlockwise
		return sy, w - 1 - sx
	}
	return sx, sy
}
