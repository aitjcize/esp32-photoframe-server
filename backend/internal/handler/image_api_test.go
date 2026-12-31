package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

func decodePNG(t *testing.T, body []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(body))
	require.NoError(t, err)
	return img
}

// requireConverterAtLeast skips when the converter predates a feature.
func requireConverterAtLeast(t *testing.T, minor, patch int) {
	t.Helper()
	requireConverter(t)
	out, err := exec.Command("epaper-image-convert", "--version").Output()
	require.NoError(t, err)
	var ma, mi, pa int
	_, err = fmt.Sscanf(strings.TrimSpace(string(out)), "%d.%d.%d", &ma, &mi, &pa)
	require.NoError(t, err)
	if ma == 0 && (mi < minor || (mi == minor && pa < patch)) {
		t.Skipf("epaper-image-convert %s is older than 0.%d.%d", strings.TrimSpace(string(out)), minor, patch)
	}
}

func TestServeImageNeedsAConfiguredDevice(t *testing.T) {
	a := newTestApp(t)
	// The admin session reaches /image but names no device.
	rec := a.admin(http.MethodGet, "/image", nil)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "no image source configured")

	_, tok := a.device(model.Device{})
	rec = a.request(http.MethodGet, "/image", nil, tok)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a device without a source")

	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, "/image", nil, "").Code)
}

func TestServeImageBypassSourceShipsPNGAndRecordsFrameState(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 80, Height: 48})

	rec := a.request(http.MethodGet, "/image", nil, tok,
		"X-Battery-Percentage", "57", "X-Firmware-Version", "2.20.1")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"), "bypass sources always ship PNG")
	assert.Equal(t, fmt.Sprint(rec.Body.Len()), rec.Header().Get("Content-Length"))
	assert.Equal(t, image.Rect(0, 0, 80, 48), decodePNG(t, rec.Body.Bytes()).Bounds())

	got := a.reload(d)
	assert.Equal(t, 57, got.BatteryLevel)
	require.NotNil(t, got.BatteryReportedAt)
	assert.Equal(t, "2.20.1", got.FirmwareVersion)

	// Out-of-range or oversized reports are ignored.
	rec = a.request(http.MethodGet, "/image", nil, tok,
		"X-Battery-Percentage", "150", "X-Firmware-Version", strings.Repeat("9", 33))
	require.Equal(t, http.StatusOK, rec.Code)
	got = a.reload(d)
	assert.Equal(t, 57, got.BatteryLevel)
	assert.Equal(t, "2.20.1", got.FirmwareVersion)
}

func TestServeImageIgnoresTheLegacySourcePathParam(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24})
	// The frame asks for the gallery, which is empty; it is served its own
	// assigned source regardless.
	rec := a.request(http.MethodGet, "/image/gallery", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, image.Rect(0, 0, 40, 24), decodePNG(t, rec.Body.Bytes()).Bounds())
}

func TestServeImageDisplayHeadersUpdateTheDevice(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Source: model.SourceFractal, Width: 80, Height: 48, Orientation: "landscape"})

	rec := a.request(http.MethodGet, "/image", nil, tok,
		"X-Display-Width", "64", "X-Display-Height", "40", "X-Display-Orientation", "portrait")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	// Rendered portrait (40x64) and rotated back to the panel's native 64x40.
	assert.Equal(t, image.Rect(0, 0, 64, 40), decodePNG(t, rec.Body.Bytes()).Bounds())
	got := a.reload(d)
	assert.Equal(t, 64, got.Width)
	assert.Equal(t, 40, got.Height)
	assert.Equal(t, "portrait", got.Orientation)

	// Bogus sizes are ignored, not stored.
	for _, v := range []string{"0", "-3", "5000", "wide"} {
		rec = a.request(http.MethodGet, "/image", nil, tok, "X-Display-Width", v, "X-Display-Height", v)
		require.Equal(t, http.StatusOK, rec.Code, "size %q", v)
	}
	got = a.reload(d)
	assert.Equal(t, 64, got.Width)
	assert.Equal(t, 40, got.Height)
}

func TestServeImageRefusesAStoredSizeOutOfRange(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 5000, Height: 480})
	rec := a.request(http.MethodGet, "/image", nil, tok)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "display size out of range")
}

func TestServeImageSourceErrors(t *testing.T) {
	a := newTestApp(t)
	cases := []struct {
		source   string
		wantCode int
		wantMsg  string
	}{
		{"no_such_source", http.StatusNotFound, "invalid source"},
		{model.SourceGallery, http.StatusNotFound, "no photos found"},
		{model.SourceURLProxy, http.StatusNotFound, "no photos found"},
	}
	for _, tc := range cases {
		t.Run(tc.source, func(t *testing.T) {
			_, tok := a.device(model.Device{Name: tc.source, Source: tc.source})
			rec := a.request(http.MethodGet, "/image", nil, tok)
			assert.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), tc.wantMsg)
		})
	}
}

func TestServeImageGalleryRunsTheConverterAndServesAThumbnail(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	photo := a.uploadPhoto(160, 96)
	d, tok := a.device(model.Device{Source: model.SourceGallery, Width: 80, Height: 48, Orientation: "landscape"})
	require.NoError(t, a.settings.Set("device_image_base_url", " https://frames.example/ "))

	rec := a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"), "firmware without a version gets PNG")
	assert.Equal(t, image.Rect(0, 0, 80, 48), decodePNG(t, rec.Body.Bytes()).Bounds())

	thumbURL := rec.Header().Get("X-Thumbnail-URL")
	require.True(t, strings.HasPrefix(thumbURL, "https://frames.example/served-image-thumbnail/"), thumbURL)
	path := strings.TrimPrefix(thumbURL, "https://frames.example")
	rec = a.request(http.MethodGet, path, nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	_, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	assert.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, path, nil, "").Code, "the thumbnail needs the frame's token")

	// The served photo lands in the frame's history (written in the background).
	eventually(t, func() bool {
		var h []model.DeviceHistory
		a.db.Where("device_id = ?", d.ID).Find(&h)
		return len(h) == 1 && h[0].ImageID == photo
	}, "history row for the served photo")
}

func TestServeImageThumbnailURLFollowsTheRequest(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	a.uploadPhoto(64, 40)
	_, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40})

	req := httptest.NewRequest(http.MethodGet, "/image", nil)
	req.Host = "server.lan:9607"
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	a.e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, strings.HasPrefix(rec.Header().Get("X-Thumbnail-URL"), "https://server.lan:9607/served-image-thumbnail/"),
		rec.Header().Get("X-Thumbnail-URL"))
}

func TestServeImageSendsEPDGZToNewFirmware(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	a.uploadPhoto(64, 40)
	_, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Firmware-Version", "2.20.0")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/x-epdgz", rec.Header().Get("Content-Type"))
	_, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	assert.Error(t, err, "the body is the compressed panel format, not PNG")

	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Firmware-Version", "2.5.0")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"), "firmware before 2.6.1 gets PNG")
}

func TestServeImageSendsTheFormatAcceptAsksFor(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	a.uploadPhoto(64, 40)
	_, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40})
	// As the CORS middleware does
	a.e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.Response().Header().Add("Vary", "Origin")
			return next(c)
		}
	})

	rec := a.request(http.MethodGet, "/image", nil, tok, "Accept", "application/x-epdgz, image/png;q=0.9")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/x-epdgz", rec.Header().Get("Content-Type"), "no version needed")
	assert.Equal(t, []string{"Origin", "Accept"}, rec.Header().Values("Vary"))
	_, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	assert.Error(t, err)

	rec = a.request(http.MethodGet, "/image", nil, tok, "Accept", "image/png", "X-Firmware-Version", "2.25.0")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"), "Accept beats the version")
	_, err = png.Decode(bytes.NewReader(rec.Body.Bytes()))
	assert.NoError(t, err)

	rec = a.request(http.MethodGet, "/image", nil, tok, "Accept", "*/*")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"), "*/* without a version gets PNG")

	// Accept sent as two fields is one list
	req := httptest.NewRequest(http.MethodGet, "/image", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Add("Accept", "image/jpeg")
	req.Header.Add("Accept", "application/x-epdgz")
	rec = httptest.NewRecorder()
	a.e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/x-epdgz", rec.Header().Get("Content-Type"))
}

// distinctGrays returns the gray levels in img, failing on any colored pixel.
func distinctGrays(t *testing.T, img image.Image) map[uint32]bool {
	t.Helper()
	levels := map[uint32]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			require.True(t, r == g && g == bl, "pixel (%d,%d) is not gray", x, y)
			levels[r>>8] = true
		}
	}
	return levels
}

func TestServeImageDithersGrayscalePanelsToTheirLevels(t *testing.T) {
	requireConverterAtLeast(t, 1, 22)
	cases := []struct {
		name      string
		dev       model.Device
		maxLevels int
		step      uint32 // every level is a multiple of it (0: any)
	}{
		{"gc4 panel", model.Device{DisplayType: "gc4"}, 4, 85},
		{"bw panel", model.Device{DisplayType: "bw"}, 2, 255},
		{"gc16 panel", model.Device{DisplayType: "gc16"}, 16, 0},
		{"E1003 board", model.Device{BoardName: "seeedstudio_reterminal_e1003"}, 16, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			a.uploadPhoto(128, 80)
			tc.dev.Source, tc.dev.Width, tc.dev.Height = model.SourceGallery, 64, 40
			_, tok := a.device(tc.dev)

			rec := a.request(http.MethodGet, "/image", nil, tok)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			levels := distinctGrays(t, decodePNG(t, rec.Body.Bytes()))
			assert.LessOrEqual(t, len(levels), tc.maxLevels)
			assert.Greater(t, len(levels), 1, "a gradient dithers to more than one level")
			if tc.step > 0 {
				for v := range levels {
					assert.Zero(t, v%tc.step, "level %d is not a multiple of %d", v, tc.step)
				}
			}
		})
	}
}

// A frame that reports a black and white panel in X-Display-Type has it
// stored, and its picture comes back in black and white only.
func TestServeImageStoresABlackAndWhitePanel(t *testing.T) {
	requireConverterAtLeast(t, 1, 22)
	a := newTestApp(t)
	a.uploadPhoto(128, 80)
	d, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40, DisplayType: "spectra6"})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Display-Type", "bw")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "bw", a.reload(d).DisplayType)
	levels := distinctGrays(t, decodePNG(t, rec.Body.Bytes()))
	assert.Equal(t, map[uint32]bool{0: true, 255: true}, levels)
}

func TestServeImageKeepsColorForColorPanels(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	a.uploadPhoto(128, 80)
	_, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40})

	rec := a.request(http.MethodGet, "/image", nil, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	img := decodePNG(t, rec.Body.Bytes())
	colored := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r != g || g != bl {
				colored++
			}
		}
	}
	assert.Positive(t, colored, "a color panel is not dithered to gray")
}

func TestServeImageConfigSyncPushesNewerServerConfig(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{
		Source: model.SourceFractal, Width: 40, Height: 24,
		DeviceConfig:             `{"rotate_interval":3600}`,
		DeviceProcessingSettings: `{"exposure":1.2}`,
		DeviceColorPalette:       `{}`,
		ConfigLastUpdated:        100,
	})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "50")
	require.Equal(t, http.StatusOK, rec.Code)
	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(rec.Header().Get("X-Config-Payload")), &payload))
	assert.JSONEq(t, `{"rotate_interval":3600}`, string(payload["config"]))
	assert.JSONEq(t, `{"exposure":1.2}`, string(payload["processing_settings"]))
	assert.NotContains(t, payload, "color_palette", "empty settings are not sent")

	// A frame that is current gets nothing, and confirms an undelivered edit.
	require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).Update("config_undelivered", true).Error)
	rec = a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "100")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("X-Config-Payload"))
	assert.False(t, a.reload(d).ConfigUndelivered)
}

// configFrame is a frame's HTTP API with settings edited on the frame.
func configFrame(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var pulls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/config":
			pulls.Add(1)
			w.Write([]byte(`{"display_orientation":"portrait","rotate_interval":60}`))
		case "/api/settings/processing":
			w.Write([]byte(`{"exposure":0.8}`))
		case "/api/settings/palette":
			w.Write([]byte(`{"black":"#000000"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &pulls
}

func TestServeImageConfigSyncPullsNewerFrameConfig(t *testing.T) {
	a := newTestApp(t)
	frame, pulls := configFrame(t)
	d, tok := a.device(model.Device{
		Source: model.SourceFractal, Width: 40, Height: 24, Host: hostOf(frame),
		ConfigLastUpdated: 100, ConfigUndelivered: true,
	})

	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "200")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "20", rec.Header().Get("X-Post-Rotate-Wait-Sec"))
	assert.Empty(t, rec.Header().Get("X-Config-Payload"))

	eventually(t, func() bool { return a.reload(d).ConfigLastUpdated == 200 }, "pulled config stored")
	got := a.reload(d)
	assert.JSONEq(t, `{"display_orientation":"portrait","rotate_interval":60}`, got.DeviceConfig)
	assert.JSONEq(t, `{"exposure":0.8}`, got.DeviceProcessingSettings)
	assert.JSONEq(t, `{"black":"#000000"}`, got.DeviceColorPalette)
	assert.Equal(t, "portrait", got.Orientation)
	assert.False(t, got.ConfigUndelivered)
	assert.EqualValues(t, 1, pulls.Load())
}

func TestServeImageConfigSyncSkipsPullForRemoteFrames(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{Source: model.SourceFractal, Width: 40, Height: 24, ConfigLastUpdated: 100})
	rec := a.request(http.MethodGet, "/image", nil, tok, "X-Config-Last-Updated", "200")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get("X-Post-Rotate-Wait-Sec"), "a frame without a host cannot be reached back")
}

func TestSyncDeviceConfigStoresWhatTheFrameReports(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{ConfigLastUpdated: 10})

	rec := a.request(http.MethodPost, "/api/device-config/sync", map[string]any{
		"config":              map[string]any{"rotate_interval": 900},
		"processing_settings": map[string]any{"contrast": 1.1},
		"color_palette":       map[string]any{"white": "#ffffff"},
		"config_last_updated": 42,
	}, tok)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeJSON[map[string]any](t, rec)
	assert.Equal(t, "synced", got["status"])

	stored := a.reload(d)
	assert.JSONEq(t, `{"rotate_interval":900}`, stored.DeviceConfig)
	assert.JSONEq(t, `{"contrast":1.1}`, stored.DeviceProcessingSettings)
	assert.JSONEq(t, `{"white":"#ffffff"}`, stored.DeviceColorPalette)
	assert.EqualValues(t, 42, stored.ConfigLastUpdated)

	// The admin session names no frame.
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodPost, "/api/device-config/sync", map[string]any{}).Code)
	assert.Equal(t, http.StatusBadRequest, a.request(http.MethodPost, "/api/device-config/sync", "{", tok).Code)
}

func TestGetDeviceConfigReturnsStoredSettings(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{
		DeviceConfig: `{"a":1}`, DeviceProcessingSettings: `{}`, DeviceColorPalette: `{"p":2}`, ConfigLastUpdated: 7,
	})
	rec := a.admin(http.MethodGet, fmt.Sprintf("/api/devices/%d/config", d.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"config":{"a":1},"color_palette":{"p":2},"config_last_updated":7,"server_urls":[]}`, rec.Body.String())

	for _, column := range []string{"config_undelivered", "schedule_edit_pending"} {
		require.NoError(t, a.db.Model(d).Update(column, true).Error)
		rec = a.admin(http.MethodGet, fmt.Sprintf("/api/devices/%d/config", d.ID), nil)
		assert.Equal(t, true, decodeJSON[map[string]any](t, rec)["undelivered"], column)
		require.NoError(t, a.db.Model(d).Update(column, false).Error)
	}

	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, "/api/devices/999/config", nil).Code)
}

// A schedule sending the frame's token fetches from this server even at a
// host the dashboard isn't on; one with another token doesn't.
func TestGetDeviceConfigReportsServerURLs(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{})
	cfg := `{"rotate_schedules":[` +
		`{"id":"00000000","cron":["0 * *"],"source":"url","url":"http://192.168.1.5:9607/image/immich","access_token":"` + tok + `"},` +
		`{"id":"11111111","cron":["0 * *"],"source":"url","url":"http://192.168.1.5:9607/image/google_photos","access_token":"stale"}]}`
	require.NoError(t, a.db.Model(d).Update("device_config", cfg).Error)

	rec := a.admin(http.MethodGet, fmt.Sprintf("/api/devices/%d/config", d.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var got struct {
		ServerURLs []string `json:"server_urls"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, []string{"http://192.168.1.5:9607/image/immich"}, got.ServerURLs)
}

func TestServedThumbnailMissingIs404(t *testing.T) {
	a := newTestApp(t)
	_, tok := a.device(model.Device{})
	rec := a.request(http.MethodGet, "/served-image-thumbnail/12345", nil, tok)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// A panel that dithers on-device gets full-color PNG, even from firmware
// that takes epdgz, and a reported X-Display-Type is stored.
func TestServeImageSendsFullColorToOnDevicePanels(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	a.uploadPhoto(128, 80)
	d, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40})

	rec := a.request(http.MethodGet, "/image", nil, tok,
		"X-Firmware-Version", "2.20.0", "X-Display-Type", "skip-dithering")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.NotEmpty(t, rec.Header().Get("X-Thumbnail-URL"))
	img := decodePNG(t, rec.Body.Bytes())
	assert.Equal(t, image.Rect(0, 0, 64, 40), img.Bounds())
	colors := map[[3]uint32]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			colors[[3]uint32{r >> 8, g >> 8, bl >> 8}] = true
		}
	}
	assert.Greater(t, len(colors), 6, "not quantized to the 6 inks")
	assert.Equal(t, "skip-dithering", a.reload(d).DisplayType)
}

// Only display types the server knows how to serve are stored: anything
// starting with "gc" would otherwise count as a 16-level gray panel.
func TestServeImageIgnoresAnUnknownDisplayType(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	a.uploadPhoto(128, 80)
	d, tok := a.device(model.Device{Source: model.SourceGallery, Width: 64, Height: 40, DisplayType: "spectra6"})

	for _, dt := range []string{"rgb", "gcx"} {
		rec := a.request(http.MethodGet, "/image", nil, tok,
			"X-Firmware-Version", "2.20.0", "X-Display-Type", dt)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "application/x-epdgz", rec.Header().Get("Content-Type"), dt)
		assert.Equal(t, "spectra6", a.reload(d).DisplayType, dt)
	}
}
