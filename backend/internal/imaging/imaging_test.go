package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"runtime"
	"testing"
)

// picture is 400x300 with a red top-left corner on blue.
func picture() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := range 300 {
		for x := range 400 {
			c := color.RGBA{B: 255, A: 255}
			if x < 100 && y < 100 {
				c = color.RGBA{R: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// withExif inserts an EXIF segment that carries an orientation and a secret.
func withExif(t *testing.T, orientation uint16) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, picture(), nil); err != nil {
		t.Fatal(err)
	}
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	tiff = binary.BigEndian.AppendUint16(tiff, orientation)
	tiff = append(tiff, "\x00\x00GPS-SECRET"...)
	segment := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{0xFF, 0xD8, 0xFF, 0xE1}, binary.BigEndian.AppendUint16(nil, uint16(len(segment)+2))...)
	return append(append(out, segment...), buf.Bytes()[2:]...)
}

func isRed(c color.Color) bool {
	r, _, b, _ := c.RGBA()
	return r > 0xC000 && b < 0x4000
}

func TestProcessTurnsScalesAndStrips(t *testing.T) {
	// Where the red corner ends up for each orientation.
	corners := map[uint16][2]bool{ // right?, bottom?
		1: {false, false}, 2: {true, false}, 3: {true, true}, 4: {false, true},
		5: {false, false}, 6: {true, false}, 7: {true, true}, 8: {false, true},
	}
	for orientation, corner := range corners {
		out, err := Process(withExif(t, orientation), 120, 2000)
		if err != nil {
			t.Fatal(err)
		}
		small, full := out[0], out[1]
		wantW, wantH, smallW, smallH := 400, 300, 120, 90
		if orientation >= 5 {
			wantW, wantH, smallW, smallH = 300, 400, 90, 120
		}
		if small.Width != smallW || small.Height != smallH || full.Width != wantW || full.Height != wantH {
			t.Errorf("orientation %d: %dx%d and %dx%d", orientation, small.Width, small.Height, full.Width, full.Height)
		}
		img, err := jpeg.Decode(bytes.NewReader(full.Data))
		if err != nil {
			t.Fatal(err)
		}
		x, y := 20, 20
		if corner[0] {
			x = wantW - 20
		}
		if corner[1] {
			y = wantH - 20
		}
		if !isRed(img.At(x, y)) {
			t.Errorf("orientation %d: the red corner is not at %d,%d", orientation, x, y)
		}
		if bytes.Contains(full.Data, []byte("GPS-SECRET")) || bytes.Contains(full.Data, []byte("Exif")) {
			t.Error("metadata survived")
		}
	}
}

func TestProcessRejects(t *testing.T) {
	encode := func(w, h int) []byte {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	// A header that claims far more pixels than the file holds.
	bomb := encode(300, 300)
	binary.BigEndian.PutUint32(bomb[16:], 60000)
	binary.BigEndian.PutUint32(bomb[20:], 60000)
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"text":  {[]byte("<svg onload=alert(1)>"), ErrUnsupported},
		"empty": {nil, ErrUnsupported},
		"gif":   {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), ErrUnsupported},
		"small": {encode(50, 50), ErrTooSmall},
		"cut":   {encode(300, 300)[:60], ErrUnsupported},
	} {
		if _, err := Process(tc.data, 100); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if _, err := Process(bomb, 100); err == nil {
		t.Error("a decompression bomb was accepted")
	}
}

// Shapes and formats that need far more memory than their file size suggests.
func TestProcessNeedsLittleMemory(t *testing.T) {
	encode := func(img image.Image) []byte {
		var buf bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	if _, err := Process(encode(image.NewRGBA64(image.Rect(0, 0, 1600, 14000))), 320, 1600); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a 16-bit picture of 22 megapixels: %v", err)
	}
	tall := encode(image.NewGray(image.Rect(0, 0, 1000, 20000)))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	out, err := Process(tall, 320, 1600)
	runtime.ReadMemStats(&after)
	if err != nil || out[1].Width < 79 || out[1].Width > 80 || out[1].Height != 1600 {
		t.Fatalf("tall picture: %v", err)
	}
	if used := (after.TotalAlloc - before.TotalAlloc) >> 20; used > 120 {
		t.Errorf("a 20 megapixel picture used %d MB", used)
	}
}

func TestLargePictureKeepsItsColours(t *testing.T) {
	big := image.NewRGBA(image.Rect(0, 0, 3500, 2500))
	draw.Draw(big, big.Bounds(), image.NewUniform(color.RGBA{B: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(big, image.Rect(0, 0, 1750, 1250), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, big, nil); err != nil {
		t.Fatal(err)
	}
	out, err := Process(buf.Bytes(), 320, 1600)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range out {
		img, err := jpeg.Decode(bytes.NewReader(r.Data))
		if err != nil {
			t.Fatal(err)
		}
		if r.Width*2500/3500-r.Height > 1 || !isRed(img.At(r.Width/4, r.Height/4)) || isRed(img.At(r.Width*3/4, r.Height*3/4)) || isRed(img.At(r.Width*3/4, r.Height/4)) {
			t.Errorf("%dx%d is distorted", r.Width, r.Height)
		}
	}
}

func TestExifOrientationSurvivesGarbage(t *testing.T) {
	whole := withExif(t, 6)
	for n := range min(len(whole), 200) {
		exifOrientation(whole[:n]) // must not panic
		progressive(whole[:n])
	}
	if got := exifOrientation(withExif(t, 99)); got != 1 {
		t.Errorf("orientation 99 = %d", got)
	}
}
