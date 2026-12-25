package imageops

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 255, 0, 255}
	blue  = color.RGBA{0, 0, 255, 255}
)

// threeBands builds a w x h image split into three equal bands (red, green,
// blue) along the long axis, so a center crop keeps only the middle color.
func threeBands(w, h int, vertical bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			pos, span := x, w
			if !vertical {
				pos, span = y, h
			}
			c := green
			switch {
			case pos < span/3:
				c = red
			case pos >= 2*span/3:
				c = blue
			}
			img.Set(x, y, c)
		}
	}
	return img
}

func rgbaAt(img image.Image, x, y int) color.RGBA {
	return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
}

func TestResizeToFillCropsWideSourceToCenter(t *testing.T) {
	// 300x100 with vertical bands; a square target keeps only the middle third.
	out := ResizeToFill(threeBands(300, 100, true), 10, 10)
	require.Equal(t, image.Rect(0, 0, 10, 10), out.Bounds())
	for _, p := range []image.Point{{0, 0}, {9, 9}, {5, 5}, {0, 9}} {
		assert.Equal(t, green, rgbaAt(out, p.X, p.Y), "pixel %v", p)
	}
}

func TestResizeToFillCropsTallSourceToCenter(t *testing.T) {
	out := ResizeToFill(threeBands(100, 300, false), 10, 10)
	require.Equal(t, image.Rect(0, 0, 10, 10), out.Bounds())
	for _, p := range []image.Point{{0, 0}, {9, 9}, {5, 5}} {
		assert.Equal(t, green, rgbaAt(out, p.X, p.Y), "pixel %v", p)
	}
}

func TestResizeToFillSameAspectKeepsAllBands(t *testing.T) {
	out := ResizeToFill(threeBands(300, 100, true), 30, 10)
	assert.Equal(t, red, rgbaAt(out, 0, 5))
	assert.Equal(t, green, rgbaAt(out, 15, 5))
	assert.Equal(t, blue, rgbaAt(out, 29, 5))
}

func TestSmartResizeToFillKeepsTargetOrientation(t *testing.T) {
	// A landscape source into a portrait target is not swapped: the output
	// has the target's dimensions.
	out := SmartResizeToFill(threeBands(300, 100, true), 48, 80)
	assert.Equal(t, image.Rect(0, 0, 48, 80), out.Bounds())
	assert.Equal(t, green, rgbaAt(out, 24, 40))
}

func TestDrawCoverHonorsDestRectAndSourceOffset(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 20, 10))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)

	// A source whose bounds do not start at the origin.
	src := image.NewRGBA(image.Rect(50, 50, 60, 60))
	draw.Draw(src, src.Bounds(), image.NewUniform(blue), image.Point{}, draw.Src)

	DrawCover(dst, image.Rect(10, 0, 20, 10), src)
	assert.Equal(t, color.RGBA{0, 0, 0, 255}, rgbaAt(dst, 9, 5), "outside the rect stays untouched")
	assert.Equal(t, blue, rgbaAt(dst, 10, 0))
	assert.Equal(t, blue, rgbaAt(dst, 19, 9))
}

func TestReadLimitedPropagatesReaderError(t *testing.T) {
	want := errors.New("read failed")
	_, err := ReadLimited(errReader{want})
	assert.ErrorIs(t, err, want)
}

func TestReadLimitedAcceptsExactlyMax(t *testing.T) {
	data, err := ReadLimited(bytes.NewReader(make([]byte, MaxImageBytes)))
	require.NoError(t, err)
	assert.Len(t, data, MaxImageBytes)
}

func TestDecodeRejectsNonImage(t *testing.T) {
	_, _, err := Decode(bytes.NewReader([]byte("definitely not an image")))
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrImageTooLarge))
}

func TestDecodeRejectsZeroDimension(t *testing.T) {
	_, _, err := Decode(bytes.NewReader(bombPNG(0, 10)))
	require.Error(t, err)
}

// jpegWithOrientation encodes a w x h JPEG and splices in a minimal EXIF APP1
// segment carrying the given Orientation tag.
func jpegWithOrientation(t *testing.T, w, h int, orientation uint16) []byte {
	var enc bytes.Buffer
	require.NoError(t, jpeg.Encode(&enc, image.NewRGBA(image.Rect(0, 0, w, h)), nil))
	exif := []byte("Exif\x00\x00" +
		"MM\x00\x2a\x00\x00\x00\x08" + // big-endian TIFF header, IFD0 at 8
		"\x00\x01" + // one entry
		"\x01\x12\x00\x03\x00\x00\x00\x01") // Orientation, SHORT, count 1
	exif = append(exif, byte(orientation>>8), byte(orientation), 0, 0)
	exif = append(exif, 0, 0, 0, 0) // no next IFD
	seg := []byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}
	raw := enc.Bytes()
	out := append([]byte{}, raw[:2]...) // SOI
	out = append(out, seg...)
	out = append(out, exif...)
	return append(out, raw[2:]...)
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestAutoOrientRotatesByExifOrientation(t *testing.T) {
	if _, err := exec.LookPath("magick"); err != nil {
		t.Skip("ImageMagick 7 (magick) not installed")
	}
	path := filepath.Join(t.TempDir(), "rot.jpg")
	// 40x20 with EXIF orientation 6 (rotate 90 CW to display).
	require.NoError(t, os.WriteFile(path, jpegWithOrientation(t, 40, 20, 6), 0o644))

	require.NoError(t, AutoOrient(path))
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	require.NoError(t, err)
	assert.Equal(t, 20, cfg.Width)
	assert.Equal(t, 40, cfg.Height)
}

func TestAutoOrientReportsMissingFile(t *testing.T) {
	if _, err := exec.LookPath("magick"); err != nil {
		t.Skip("ImageMagick 7 (magick) not installed")
	}
	err := AutoOrient(filepath.Join(t.TempDir(), "nope.jpg"))
	assert.ErrorContains(t, err, "magick auto-orient")
}

// opaque is an image without SubImage.
type opaque struct{ image.Image }

func TestCropCover(t *testing.T) {
	// Each row in its own gray, not starting at (0, 0)
	src := image.NewGray(image.Rect(10, 20, 110, 220))
	for y := 0; y < 200; y++ {
		for x := 0; x < 100; x++ {
			src.SetGray(10+x, 20+y, color.Gray{uint8(y)})
		}
	}
	for _, c := range []struct {
		w, h     int
		y        float64
		wantW    int
		wantH    int
		wantGray uint8
	}{
		{800, 400, 0, 100, 50, 0},
		{800, 400, 0.5, 100, 50, 75},
		{800, 400, 1, 100, 50, 150},
		{100, 200, 0.2, 100, 200, 0},
	} {
		for _, img := range []image.Image{src, opaque{src}} {
			got := CropCover(img, c.w, c.h, 0.5, c.y)
			b := got.Bounds()
			assert.Equal(t, [2]int{c.wantW, c.wantH}, [2]int{b.Dx(), b.Dy()})
			r, _, _, _ := got.At(b.Min.X, b.Min.Y).RGBA()
			assert.Equal(t, c.wantGray, uint8(r>>8), "%dx%d at %v", c.w, c.h, c.y)
		}
	}
}
