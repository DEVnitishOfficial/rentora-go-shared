package images

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

// phonePhoto is a JPEG, red on the left, with an EXIF block holding an
// orientation and a fake GPS text.
func phonePhoto(t *testing.T, w, h, orientation int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{B: 255, A: 255}
			if x < w/2 {
				c = color.RGBA{R: 255, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	exif = binary.BigEndian.AppendUint16(exif, uint16(orientation))
	exif = append(exif, "\x00\x00\x00\x00\x00\x00GPS 12.9352N"...)
	app1 := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(exif)+2))
	raw := out.Bytes()
	return bytes.Join([][]byte{raw[:2], app1, exif, raw[2:]}, nil)
}

func TestCleanRemovesHiddenData(t *testing.T) {
	out, err := Clean(phonePhoto(t, 80, 40, 1))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("GPS")) || bytes.Contains(out, []byte("Exif")) {
		t.Error("the location is still in the file")
	}
}

func TestCleanKeepsPhotosUpright(t *testing.T) {
	// Where the red half ends up: a point that must be red, in a 80x40 photo.
	for orientation, red := range map[int]image.Point{
		1: {5, 20}, 2: {75, 20}, 3: {75, 20}, 4: {5, 20},
		5: {20, 5}, 6: {20, 5}, 7: {20, 75}, 8: {20, 75},
		0: {5, 20}, 99: {5, 20},
	} {
		out, err := Clean(phonePhoto(t, 80, 40, orientation))
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		if r, _, b, _ := img.At(red.X, red.Y).RGBA(); r < b {
			t.Errorf("orientation %d: %v is not red", orientation, red)
		}
	}
}

func TestCleanMakesLargePhotosSmaller(t *testing.T) {
	out, err := Clean(phonePhoto(t, 4000, 1000, 6))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 512 || cfg.Height != 2048 {
		t.Errorf("got %dx%d, %v", cfg.Width, cfg.Height, err)
	}
}

func TestCleanRefuses(t *testing.T) {
	var gifFile, pngFile bytes.Buffer
	if err := gif.Encode(&gifFile, image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black}), nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pngFile, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	bomb := bytes.Clone(pngFile.Bytes())
	copy(bomb[16:], []byte{0, 1, 0, 0, 0, 1, 0, 0}) // claims 65536x65536
	for name, raw := range map[string][]byte{
		"nothing": nil, "html": []byte("<html>"), "gif": gifFile.Bytes(), "cut off": pngFile.Bytes()[:40], "huge": bomb,
		"broken exif": {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF, 'E'},
	} {
		if _, err := Clean(raw); !errors.Is(err, ErrNotAPicture) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func FuzzOrientation(f *testing.F) {
	f.Add([]byte("\xFF\xD8\xFF\xE1\x00\x10Exif\x00\x00II*\x00\x08\x00\x00\x00"))
	f.Fuzz(func(_ *testing.T, raw []byte) { orientation(raw) }) // must not panic
}
