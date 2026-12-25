package handler

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"net/http"
	"os/exec"
	"testing"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func dateJPEG(t *testing.T, value string) []byte {
	t.Helper()
	var jpg bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 30, 40)), nil))
	tiff := make([]byte, 64)
	copy(tiff, []byte{'I', 'I', 42, 0, 8, 0, 0, 0})
	u16 := func(p int, v uint16) { binary.LittleEndian.PutUint16(tiff[p:], v) }
	u32 := func(p int, v uint32) { binary.LittleEndian.PutUint32(tiff[p:], v) }
	u16(8, 1)
	u16(10, 0x8769)
	u16(12, 4)
	u32(14, 1)
	u32(18, 26)
	u16(26, 1)
	u16(28, 0x9003)
	u16(30, 2)
	u32(32, 20)
	u32(36, 44)
	copy(tiff[44:], value+"\x00")
	exif := append([]byte("Exif\x00\x00"), tiff...)
	segment := []byte{255, 225, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}
	return append(append(append([]byte{}, jpg.Bytes()[:2]...), append(segment, exif...)...), jpg.Bytes()[2:]...)
}

func TestGalleryCaptureDateSurvivesUploadAndScheduledSource(t *testing.T) {
	a := newTestApp(t)
	rec := a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "crop.png", gradientPNG(t, 30, 40), map[string]string{"photo_taken_at": "2020-06-07T23:59:58Z", "photo_date_local": "true"}))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := decodeJSON[map[string]any](t, rec)
	assert.Equal(t, "2020-06-07T23:59:58Z", got["photo_taken_at"])
	assert.Equal(t, true, got["photo_date_local"])
	var stored model.Image
	require.NoError(t, a.db.First(&stored, uint(got["id"].(float64))).Error)
	require.NotNil(t, stored.PhotoTakenAt)
	assert.Equal(t, 2020, stored.PhotoTakenAt.Year())
	assert.NotEqual(t, stored.CreatedAt.Year(), stored.PhotoTakenAt.Year())
	source := service.NewGallerySource(a.db, a.dataDir)
	resp, err := source.Fetch(&imagesource.Request{Device: &model.Device{ShowPhotoDate: true}, Width: 30, Height: 40, Orientation: "portrait"})
	require.NoError(t, err)
	require.NotNil(t, resp.PhotoTakenAt)
	assert.Equal(t, "2020-06-07", resp.PhotoTakenAt.Format("2006-01-02"))
	assert.True(t, resp.PhotoDateLocal)
	list := a.admin(http.MethodGet, "/api/gallery/photos?source=gallery", nil)
	var payload struct {
		Photos []struct {
			PhotoTakenAt   *time.Time `json:"photo_taken_at"`
			PhotoDateLocal bool       `json:"photo_date_local"`
		}
	}
	payload = decodeJSON[struct {
		Photos []struct {
			PhotoTakenAt   *time.Time `json:"photo_taken_at"`
			PhotoDateLocal bool       `json:"photo_date_local"`
		}
	}](t, list)
	require.Len(t, payload.Photos, 1)
	require.NotNil(t, payload.Photos[0].PhotoTakenAt)
	assert.True(t, payload.Photos[0].PhotoDateLocal)
}

func TestGalleryReadsEXIFDateAndDoesNotInventOne(t *testing.T) {
	if _, err := exec.LookPath("magick"); err != nil {
		t.Skip("ImageMagick not installed")
	}
	a := newTestApp(t)
	withDate := a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "camera.jpg", dateJPEG(t, "2020:06:07 23:59:58"), nil))
	require.Equal(t, http.StatusCreated, withDate.Code, withDate.Body.String())
	assert.Equal(t, "2020-06-07T23:59:58Z", decodeJSON[map[string]any](t, withDate)["photo_taken_at"])
	unknown := a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "unknown.png", gradientPNG(t, 4, 4), nil))
	require.Equal(t, http.StatusCreated, unknown.Code, unknown.Body.String())
	assert.Nil(t, decodeJSON[map[string]any](t, unknown)["photo_taken_at"])
	cleared := a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "hidden-date.jpg", dateJPEG(t, "2020:06:07 23:59:58"), map[string]string{"photo_taken_at": ""}))
	require.Equal(t, http.StatusCreated, cleared.Code, cleared.Body.String())
	assert.Nil(t, decodeJSON[map[string]any](t, cleared)["photo_taken_at"])
}

func TestGalleryInvalidCaptureDateStoresNothing(t *testing.T) {
	a := newTestApp(t)
	for _, fields := range []map[string]string{{"photo_taken_at": "today"}, {"photo_taken_at": "2020-02-31T00:00:00Z"}, {"photo_taken_at": "2020-06-07T00:00:00Z", "photo_date_local": "maybe"}} {
		rec := a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "bad.png", gradientPNG(t, 4, 4), fields))
		assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	}
	var n int64
	a.db.Model(&model.Image{}).Count(&n)
	assert.Zero(t, n)
}
