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
	// maxDecoded bounds the memory for one decoded picture: a small file can
	// claim to be enormous. It allows 50 megapixels from a phone camera.
	maxDecoded = 160 << 20
	minSide    = 200
	quality    = 82
)

// Rendition is one size of a picture.
type Rendition struct {
	Width, Height int
	Data          []byte
}

// decodedSize estimates what decoding will need.
func decodedSize(cfg image.Config, format string, data []byte) int64 {
	perPixel := int64(4)
	switch {
	case format == "jpeg" && progressive(data):
		perPixel = 15 // all coefficients are kept until the end
	case format == "jpeg":
		perPixel = 3
	case cfg.ColorModel == color.RGBA64Model || cfg.ColorModel == color.NRGBA64Model || cfg.ColorModel == color.Gray16Model:
		perPixel = 8
	}
	return int64(cfg.Width) * int64(cfg.Height) * perPixel
}

// Process decodes a picture, turns it upright and renders it so that it fits
// into squares of the given sizes, largest last. A picture is never enlarged.
func Process(data []byte, sizes ...int) ([]Rendition, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupported
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 1<<16 || cfg.Height > 1<<16 || decodedSize(cfg, format, data) > maxDecoded {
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

	// The largest size is made from the upload, every other one from it.
	largest := turn(fit(shrink(src, sizes[len(sizes)-1]), sizes[len(sizes)-1]), orientation)
	out := make([]Rendition, 0, len(sizes))
	for _, size := range sizes {
		img := fit(largest, size)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
		out = append(out, Rendition{Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Data: buf.Bytes()})
	}
	return out, nil
}

// shrink averages whole blocks of pixels until the picture is less than twice
// as large as needed. It works in strips, so it needs little memory whatever
// the shape of the picture. Transparent areas become white.
func shrink(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	k := max(1, max(b.Dx(), b.Dy())/size)
	w, h := max(1, b.Dx()/k), max(1, b.Dy()/k)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	strip := image.NewRGBA(image.Rect(0, 0, b.Dx(), k))
	white := image.NewUniform(color.White)
	for y := range h {
		draw.Draw(strip, strip.Bounds(), white, image.Point{}, draw.Src)
		draw.Draw(strip, strip.Bounds(), src, image.Pt(b.Min.X, b.Min.Y+y*k), draw.Over)
		for x := range w {
			var sum [3]int
			for row := range min(k, b.Dy()) {
				line := strip.Pix[row*strip.Stride+x*k*4:]
				for i := range min(k, b.Dx()) {
					sum[0] += int(line[i*4])
					sum[1] += int(line[i*4+1])
					sum[2] += int(line[i*4+2])
				}
			}
			n := min(k, b.Dy()) * min(k, b.Dx())
			out.SetRGBA(x, y, color.RGBA{R: uint8(sum[0] / n), G: uint8(sum[1] / n), B: uint8(sum[2] / n), A: 255})
		}
	}
	return out
}

// fit scales a picture down to a square of the given size.
func fit(src *image.RGBA, size int) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	long := max(w, h)
	if long <= size {
		return src
	}
	out := image.NewRGBA(image.Rect(0, 0, max(1, w*size/long), max(1, h*size/long)))
	draw.CatmullRom.Scale(out, out.Bounds(), src, src.Bounds(), draw.Src, nil)
	return out
}

// turn makes a picture upright according to its EXIF orientation.
func turn(src *image.RGBA, orientation int) *image.RGBA {
	if orientation == 1 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if orientation >= 5 { // width and height swap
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
			out.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return out
}

// segments walks the header of a JPEG until its image data. visit returns false
// to stop.
func segments(data []byte, visit func(marker byte, body []byte) bool) {
	for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
		marker, size := data[i+1], int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(data) || !visit(marker, data[i+4:i+2+size]) {
			return
		}
		i += 2 + size
	}
}

// progressive reports whether a JPEG is sent in several passes. A header that
// cannot be followed counts as progressive, the expensive case.
func progressive(data []byte) bool {
	found := true
	segments(data, func(marker byte, _ []byte) bool {
		if marker == 0xC0 || marker == 0xC1 {
			found = false
		}
		return marker < 0xC0 || marker > 0xC2
	})
	return found
}

// exifOrientation reads how a camera was held, 1 (upright) to 8. Anything
// unexpected means upright.
func exifOrientation(data []byte) int {
	orientation := 1
	segments(data, func(marker byte, body []byte) bool {
		if marker != 0xE1 || !bytes.HasPrefix(body, []byte("Exif\x00\x00")) {
			return true
		}
		orientation = tiffOrientation(body[6:])
		return false
	})
	return orientation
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
