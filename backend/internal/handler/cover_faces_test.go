package handler

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// Read before a test app changes the working directory
var portrait, errPortrait = os.ReadFile("../../pkg/faces/testdata/portrait.jpg")

// tallPhoto has a face in its upper fifth, on red, and is blue below: a
// landscape crop of its center shows only blue.
func tallPhoto(t *testing.T) []byte {
	t.Helper()
	require.NoError(t, errPortrait)
	face, _, err := image.Decode(bytes.NewReader(portrait))
	require.NoError(t, err)
	img := image.NewRGBA(image.Rect(0, 0, 400, 1200))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0, 0, 255, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, 400, 400), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(100, 40, 300, 300), face, image.Pt(100, 0), draw.Src)
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}

func TestCoverKeepsTheFaceOfAPhoto(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	rec := a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "p.png", tallPhoto(t), nil))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	for _, collage := range []bool{false, true} {
		_, tok := a.device(model.Device{Source: model.SourceGallery, Width: 160, Height: 96,
			Orientation: "landscape", EnableCollage: collage, DisplayType: "skip-dithering"})
		rec := a.request(http.MethodGet, "/image", nil, tok)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		r, _, b, _ := decodePNG(t, rec.Body.Bytes()).At(3, 48).RGBA()
		assert.Greater(t, r, b, "collage %v", collage)
	}
}

func TestCropPosition(t *testing.T) {
	a := newTestApp(t)
	ask := func(body map[string]any) (int, map[string]float64) {
		rec := a.admin(http.MethodPost, "/api/crop-position", body)
		if rec.Code != http.StatusOK {
			return rec.Code, nil
		}
		return rec.Code, decodeJSON[map[string]float64](t, rec)
	}
	photo := tallPhoto(t)
	code, at := ask(map[string]any{"photo": photo, "width": 800, "height": 480})
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, 0.5, at["x"])
	assert.Less(t, at["y"], 0.2)

	for _, bad := range []map[string]any{
		{"width": 800, "height": 480},
		{"photo": []byte("not a photo"), "width": 800, "height": 480},
		{"photo": photo, "height": 480},
	} {
		code, _ = ask(bad)
		assert.Equal(t, http.StatusBadRequest, code)
	}
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, "/api/crop-position", nil, "").Code)
}

func TestLayoutPreviewKeepsFaces(t *testing.T) {
	needsChrome(t)
	a := newTestApp(t)
	at := func(mode, layout string) string {
		rec := a.admin(http.MethodPost, "/api/layout-preview", map[string]any{
			"width": 800, "height": 480, "layout": layout, "show_date": true,
			"display_mode": mode, "photo": tallPhoto(t),
		})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		html := decodeJSON[map[string]any](t, rec)["html"].(string)
		return regexp.MustCompile(`object-position: ([^;"]*)`).FindStringSubmatch(html)[1]
	}
	for _, layout := range []string{"photo_overlay", "photo_info", "side_panel"} {
		assert.Equal(t, "50.00% 50.00%", at("fit", layout))
		assert.Regexp(t, `^50\.00% 1?\d\.\d\d%$`, at("cover", layout), layout)
	}
}
