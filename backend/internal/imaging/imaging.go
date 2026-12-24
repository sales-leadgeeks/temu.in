// Package imaging turns an uploaded picture into clean JPEG files. Only pixels
// survive: location, camera data and anything else hidden in the upload is
// left behind.
package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var (
	ErrUnsupported = errors.New("not a JPEG, PNG or WebP image")
	ErrTooLarge    = errors.New("the image has too many pixels")
	ErrTooSmall    = errors.New("the image is too small")
)

const (
	// maxPixels bounds memory: a small file can claim to be enormous.
	maxPixels = 50_000_000
	minSide   = 200
	quality   = 82
)

// Rendition is one size of a picture.
type Rendition struct {
	Width, Height int
	Data          []byte
}

// Process decodes a picture, turns it upright and renders it at the given
// widths. A picture is never enlarged.
func Process(data []byte, widths ...int) ([]Rendition, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupported
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
		return nil, ErrTooLarge
	}
	if min(cfg.Width, cfg.Height) < minSide {
		return nil, ErrTooSmall
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupported
	}
	orientation := 1
	if format == "jpeg" {
		orientation = exifOrientation(data)
	}

	out := make([]Rendition, 0, len(widths))
	for _, width := range widths {
		img := render(src, orientation, width)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		out = append(out, Rendition{Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Data: buf.Bytes()})
	}
	return out, nil
}

// render scales first and turns after, so the expensive step sees few pixels.
func render(src image.Image, orientation, width int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	turned := orientation >= 5 // width and height swap
	shown := w
	if turned {
		shown = h
	}
	if shown > width {
		w, h = max(1, w*width/shown), max(1, h*width/shown)
	}
	scaled := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(scaled, scaled.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src) // behind transparency
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), src, b, draw.Over, nil)
	if orientation == 1 {
		return scaled
	}

	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if turned {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			out.SetRGBA(dx, dy, scaled.RGBAAt(x, y))
		}
	}
	return out
}

// exifOrientation reads how a camera was held, 1 (upright) to 8. Anything
// unexpected means upright.
func exifOrientation(data []byte) int {
	for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
		marker, size := data[i+1], int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(data) {
			return 1
		}
		segment := data[i+4 : i+2+size]
		if marker == 0xE1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			return tiffOrientation(segment[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if tiff[0] == 'M' {
		order = binary.BigEndian
	}
	offset := int64(order.Uint32(tiff[4:]))
	if offset+2 > int64(len(tiff)) {
		return 1
	}
	entries := tiff[offset+2:]
	for range order.Uint16(tiff[offset:]) {
		if len(entries) < 12 {
			return 1
		}
		if order.Uint16(entries) == 0x0112 {
			if v := int(order.Uint16(entries[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}
