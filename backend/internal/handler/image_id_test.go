package handler

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

var imageIDPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

func TestServedImageID(t *testing.T) {
	conn := uint(3)
	gallery := model.Image{ID: 7, Source: model.SourceGallery}
	immich := model.Image{ID: 9, Source: "immich", ExternalID: "abc-uuid", ConnectionID: &conn}

	assert.Equal(t, "", servedImageID(nil), "no library photo, no id")

	id := servedImageID([]model.Image{gallery})
	assert.Regexp(t, imageIDPattern, id)
	assert.Equal(t, id, servedImageID([]model.Image{gallery}), "stable across serves")
	assert.NotEqual(t, id, servedImageID([]model.Image{{ID: 8, Source: model.SourceGallery}}))

	// A synced photo keeps its id when a resync gives it a new row.
	resynced := immich
	resynced.ID = 42
	assert.Equal(t, servedImageID([]model.Image{immich}), servedImageID([]model.Image{resynced}))
	other := uint(4)
	elsewhere := immich
	elsewhere.ConnectionID = &other
	assert.NotEqual(t, servedImageID([]model.Image{immich}), servedImageID([]model.Image{elsewhere}),
		"the same asset id on another connection is another photo")

	// A collage is its own picture, and its order matters.
	pair := servedImageID([]model.Image{gallery, immich})
	assert.Regexp(t, imageIDPattern, pair)
	assert.NotEqual(t, id, pair)
	assert.NotEqual(t, pair, servedImageID([]model.Image{immich, gallery}))
}

func TestLookupServedImageIDNeedsEveryRow(t *testing.T) {
	a := newTestApp(t)
	photo := a.uploadPhoto(16, 16)
	assert.Regexp(t, imageIDPattern, lookupServedImageID(a.db, []uint{photo}))
	assert.Equal(t, "", lookupServedImageID(a.db, nil))
	assert.Equal(t, "", lookupServedImageID(a.db, []uint{photo, 0}))
	assert.Equal(t, "", lookupServedImageID(a.db, []uint{999999}))
}

func TestServeImageSendsAStableImageIDForLibraryPhotos(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	a.uploadPhoto(64, 40)
	_, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40})

	rec := a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	first := rec.Header().Get("X-Image-Id")
	assert.Regexp(t, imageIDPattern, first)

	// The only photo comes back, with the same id.
	rec = a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, first, rec.Header().Get("X-Image-Id"))
}

func TestServeImageSendsNoImageIDWithoutAStableSource(t *testing.T) {
	// Generated pictures (bypass path).
	a := newTestApp(t)
	_, tok := a.device(model.Device{Name: "fractal", Source: model.SourceFractal, Width: 40, Height: 24})
	rec := a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, has := rec.Header()["X-Image-Id"]
	assert.False(t, has)

	// A URL whose content can change between fetches (converter path).
	requireConverter(t)
	img := gradientPNG(t, 64, 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(img)
	}))
	defer srv.Close()
	require.NoError(t, a.db.Create(&model.URLSource{URL: srv.URL + "/pic.png"}).Error)
	_, tok = a.device(model.Device{Name: "url", Source: model.SourceURLProxy, Width: 64, Height: 40})
	rec = a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, has = rec.Header()["X-Image-Id"]
	assert.False(t, has)
}
