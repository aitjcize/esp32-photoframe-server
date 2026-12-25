package handler

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// pictureAt is the picture_at the device list reports, nil when left out.
func (a *testApp) pictureAt(d model.Device) *time.Time {
	a.t.Helper()
	rec := a.admin(http.MethodGet, "/api/devices", nil)
	require.Equal(a.t, http.StatusOK, rec.Code)
	for _, got := range decodeJSON[[]model.Device](a.t, rec) {
		if got.ID == d.ID {
			return got.PictureAt
		}
	}
	a.t.Fatalf("device %d is not listed", d.ID)
	return nil
}

func picturePath(d model.Device) string { return fmt.Sprintf("/api/devices/%d/picture", d.ID) }

func (a *testApp) picture(d model.Device) image.Config {
	a.t.Helper()
	rec := a.admin(http.MethodGet, picturePath(d), nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(a.t, "image/jpeg", rec.Header().Get("Content-Type"))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	require.NoError(a.t, err)
	return cfg
}

func TestServedPictureIsKeptForTheFrame(t *testing.T) {
	a := newTestApp(t)
	// Its panel is turned: the picture is kept upright, and small
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 800, Height: 480, Orientation: "portrait"})
	other, _ := a.device(model.Device{Source: model.SourceFractal, Width: 80, Height: 48})
	assert.Nil(t, a.pictureAt(d))
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, picturePath(d), nil).Code)

	before := time.Now().Add(-2 * time.Second)
	require.Equal(t, http.StatusOK, a.request(http.MethodGet, "/image", nil, tok).Code)
	at := a.pictureAt(d)
	require.NotNil(t, at)
	assert.WithinRange(t, *at, before, time.Now().Add(2*time.Second))
	cfg := a.picture(d)
	assert.Equal(t, [2]int{240, 400}, [2]int{cfg.Width, cfg.Height})
	assert.Nil(t, a.pictureAt(other))

	// For the dashboard and the app, not for a frame's token
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, picturePath(d), nil, "").Code)
	assert.Equal(t, http.StatusForbidden, a.request(http.MethodGet, picturePath(d), nil, tok).Code)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, "/api/devices/x/picture", nil).Code)

	require.Equal(t, http.StatusOK, a.admin(http.MethodDelete, fmt.Sprintf("/api/devices/%d", d.ID), nil).Code)
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, picturePath(d), nil).Code)

	// Removing a number no frame has yet does nothing to the one that gets it
	a.admin(http.MethodDelete, fmt.Sprintf("/api/devices/%d", other.ID+1), nil)
	next, tok := a.device(model.Device{Source: model.SourceFractal, Width: 80, Height: 48})
	require.Equal(t, other.ID+1, next.ID)
	require.Equal(t, http.StatusOK, a.request(http.MethodGet, "/image", nil, tok).Code)
	assert.NotNil(t, a.pictureAt(next))
}

func TestConvertedAndPushedPicturesAreKept(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	photo := a.uploadPhoto(160, 96)
	served, tok := a.device(model.Device{Source: model.SourceGallery, Width: 80, Height: 48})
	require.Equal(t, http.StatusOK, a.request(http.MethodGet, "/image", nil, tok).Code)
	assert.NotNil(t, a.pictureAt(served))
	a.picture(served)

	frame := newFakeFrame(t, `{"device_name":"F","width":64,"height":40,"version":"2.20.0"}`)
	pushed, _ := a.device(model.Device{Host: hostOf(frame.srv), Width: 64, Height: 40})
	off, _ := a.device(model.Device{Host: "127.0.0.1:1", Width: 64, Height: 40})
	for _, d := range []model.Device{pushed, off} {
		a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": photo})
	}
	assert.NotNil(t, a.pictureAt(pushed))
	rec := a.admin(http.MethodGet, picturePath(pushed), nil)
	assert.Equal(t, frame.thumbs[0], rec.Body.Bytes(), "as the frame was sent it")
	assert.Nil(t, a.pictureAt(off), "it never got the picture")
}
