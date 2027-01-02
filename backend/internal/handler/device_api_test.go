package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// fakeFrame is a frame's HTTP API: system info, its settings, and the image
// upload endpoint, which records what it was sent.
type fakeFrame struct {
	srv      *httptest.Server
	mu       sync.Mutex
	pushes   [][]byte
	thumbs   [][]byte
	sysInfo  string
	password string
	// Answers every picture with this status and body, when set
	refuseStatus int
	refuseBody   string
}

func newFakeFrame(t *testing.T, sysInfo string) *fakeFrame {
	t.Helper()
	f := &fakeFrame{sysInfo: sysInfo}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.password != "" {
			if _, pass, _ := r.BasicAuth(); pass != f.password {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		switch r.URL.Path {
		case "/api/system-info":
			w.Write([]byte(f.sysInfo))
		case "/api/config":
			w.Write([]byte(`{"display_orientation":"portrait","rotate_interval":1800}`))
		case "/api/settings/processing":
			w.Write([]byte(`{"exposure":1.1}`))
		case "/api/settings/palette":
			w.Write([]byte(`{"white":"#fefefe"}`))
		case "/api/display-image":
			require.NoError(t, r.ParseMultipartForm(32<<20))
			read := func(field string) []byte {
				file, _, err := r.FormFile(field)
				if err != nil {
					return nil
				}
				defer file.Close()
				data, _ := io.ReadAll(file)
				return data
			}
			if f.refuseStatus != 0 {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(f.refuseStatus)
				w.Write([]byte(f.refuseBody))
				return
			}
			f.mu.Lock()
			f.pushes = append(f.pushes, read("image"))
			f.thumbs = append(f.thumbs, read("thumbnail"))
			f.mu.Unlock()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeFrame) pushed() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.pushes...)
}

const kitchenInfo = `{"device_name":"Kitchen","width":1200,"height":1600,"board_name":"waveshare_photopainter_73","version":"2.20.0","display_type":"gc16"}`

func TestAddDeviceReadsTheFramesSettings(t *testing.T) {
	a := newTestApp(t)
	frame := newFakeFrame(t, kitchenInfo)
	cal := model.Connection{Source: model.SourceGoogleCalendar, Name: "Cal", Enabled: true}
	require.NoError(t, a.db.Create(&cal).Error)

	rec := a.admin(http.MethodPost, "/api/devices", map[string]any{
		"host": hostOf(frame.srv), "show_date": true, "calendar_connection_id": cal.ID,
		"max_calendar_events": 5,
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	d := decodeJSON[model.Device](t, rec)
	assert.Equal(t, "Kitchen", d.Name)
	assert.Equal(t, 1200, d.Width)
	assert.Equal(t, 1600, d.Height)
	assert.Equal(t, "portrait", d.Orientation)
	assert.Equal(t, "waveshare_photopainter_73", d.BoardName)
	assert.Equal(t, "gc16", d.DisplayType)
	assert.Equal(t, model.LayoutPhotoOverlay, d.Layout, "the layout defaults to the overlay")
	assert.Equal(t, "cover", d.DisplayMode)
	assert.True(t, d.ShowDate)
	require.NotNil(t, d.CalendarConnectionID)
	assert.Equal(t, cal.ID, *d.CalendarConnectionID)
	assert.Equal(t, 5, d.MaxCalendarEvents)

	stored := a.reload(d)
	assert.Equal(t, 5, stored.MaxCalendarEvents)
	assert.JSONEq(t, `{"display_orientation":"portrait","rotate_interval":1800}`, stored.DeviceConfig)
	assert.JSONEq(t, `{"exposure":1.1}`, stored.DeviceProcessingSettings)
	assert.JSONEq(t, `{"white":"#fefefe"}`, stored.DeviceColorPalette)
}

func TestAddDeviceFallsBackWhenTheFrameCannotBeRead(t *testing.T) {
	a := newTestApp(t)
	locked := newFakeFrame(t, kitchenInfo)
	locked.password = "frame-pw"

	cases := []struct {
		name         string
		host         string
		password     string
		wantAuthReq  bool
		wantPassword bool
	}{
		{"unreachable", "127.0.0.1:1", "", false, false},
		{"refuses the password", hostOf(locked.srv), "wrong", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := a.admin(http.MethodPost, "/api/devices", map[string]any{"host": tc.host, "http_password": tc.password})
			require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
			d := decodeJSON[model.Device](t, rec)
			assert.Equal(t, tc.host, d.Name, "named after its host")
			assert.Equal(t, 800, d.Width)
			assert.Equal(t, 480, d.Height)
			assert.Equal(t, "landscape", d.Orientation)
			assert.Equal(t, tc.wantAuthReq, d.AuthRequired)
			assert.Equal(t, tc.wantPassword, d.HTTPPasswordSet)
			assert.NotContains(t, rec.Body.String(), `"wrong"`, "the password is never echoed")
		})
	}

	// With the right password the frame's own settings are read.
	rec := a.admin(http.MethodPost, "/api/devices", map[string]any{"host": hostOf(locked.srv), "http_password": "frame-pw"})
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, "Kitchen", decodeJSON[model.Device](t, rec).Name)
}

func TestAddDeviceValidatesInput(t *testing.T) {
	a := newTestApp(t)
	cases := []struct {
		name string
		body any
		msg  string
	}{
		{"no host", map[string]any{"host": ""}, "host required"},
		{"long password", map[string]any{"host": "h", "http_password": strings.Repeat("p", 200)}, "frame password must be at most"},
		{"malformed", "{", "invalid request"},
		{"too many events", map[string]any{"host": "h", "max_calendar_events": 11}, "max_calendar_events"},
		{"negative events", map[string]any{"host": "h", "max_calendar_events": -1}, "max_calendar_events"},
	}
	for _, tc := range cases {
		rec := a.admin(http.MethodPost, "/api/devices", tc.body)
		assert.Equal(t, http.StatusBadRequest, rec.Code, tc.name)
		assert.Contains(t, rec.Body.String(), tc.msg, tc.name)
	}
	rec := a.admin(http.MethodGet, "/api/devices", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "[]", strings.TrimSpace(rec.Body.String()))
}

func TestUpdateDeviceStoresServerSideFields(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Old", Host: "old.local"})
	immich := model.Connection{Source: model.SourceImmich, Name: "NAS", Enabled: true}
	syno := model.Connection{Source: model.SourceSynologyPhotos, Name: "DS", Enabled: true}
	require.NoError(t, a.db.Create(&immich).Error)
	require.NoError(t, a.db.Create(&syno).Error)

	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID), map[string]any{
		"name": "Hall", "host": "hall.local", "orientation": "portrait",
		"source": model.SourceImmich, "image_connection_id": immich.ID,
		"background_color": "#112233", "calendar_connection_id": 0, "display_mode": "fit",
		"show_weather": true, "weather_lat": 25.03, "weather_lon": 121.56,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := a.reload(d)
	assert.Equal(t, "Hall", got.Name)
	assert.Equal(t, "hall.local", got.Host)
	assert.Equal(t, "portrait", got.Orientation)
	assert.Equal(t, model.SourceImmich, got.Source)
	require.NotNil(t, got.ImageConnectionID)
	assert.Equal(t, immich.ID, *got.ImageConnectionID)
	assert.Equal(t, "#112233", got.BackgroundColor)
	assert.Nil(t, got.CalendarConnectionID, "0 means the first connected account")
	assert.Equal(t, "fit", got.DisplayMode)
	assert.Equal(t, model.LayoutPhotoOverlay, got.Layout)
	assert.True(t, got.ShowWeather)
	assert.InDelta(t, 25.03, got.WeatherLat, 1e-9)

	// A connection of another source cannot back the frame's image source.
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID), map[string]any{
		"source": model.SourceImmich, "image_connection_id": syno.ID,
	})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "image_connection_id")

	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID), "{").Code)
}

func TestUpdateDeviceSetsTheCalendarEventCount(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Host: "hall.local"})
	put := func(body map[string]any) int {
		return a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID), body).Code
	}

	require.Equal(t, http.StatusOK, put(map[string]any{"host": "hall.local", "max_calendar_events": 10}))
	assert.Equal(t, 10, a.reload(d).MaxCalendarEvents)

	// A client that does not send the field leaves it alone.
	require.Equal(t, http.StatusOK, put(map[string]any{"host": "hall.local"}))
	assert.Equal(t, 10, a.reload(d).MaxCalendarEvents)

	for _, bad := range []int{-1, 11} {
		assert.Equal(t, http.StatusBadRequest, put(map[string]any{"host": "hall.local", "max_calendar_events": bad}), "%d", bad)
	}
	assert.Equal(t, 10, a.reload(d).MaxCalendarEvents, "a rejected value changes nothing")

	require.Equal(t, http.StatusOK, put(map[string]any{"host": "hall.local", "max_calendar_events": 0}))
	assert.Equal(t, 0, a.reload(d).MaxCalendarEvents, "0 is back to automatic")
}

func TestUpdateDeviceSetsTheRotationOrder(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Host: "hall.local"})
	assert.Equal(t, model.RotationRandom, a.reload(d).RotationOrder, "the default")
	put := func(body map[string]any) int {
		return a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID), body).Code
	}

	require.Equal(t, http.StatusOK, put(map[string]any{"host": "hall.local", "rotation_order": model.RotationNewestFirst}))
	assert.Equal(t, model.RotationNewestFirst, a.reload(d).RotationOrder)

	// A client that does not send the field leaves it alone.
	require.Equal(t, http.StatusOK, put(map[string]any{"host": "hall.local"}))
	assert.Equal(t, model.RotationNewestFirst, a.reload(d).RotationOrder)

	for _, bad := range []string{"", "sequential", "RANDOM"} {
		assert.Equal(t, http.StatusBadRequest, put(map[string]any{"host": "hall.local", "rotation_order": bad}), "%q", bad)
	}
	assert.Equal(t, model.RotationNewestFirst, a.reload(d).RotationOrder, "a rejected value changes nothing")
}

func TestUpdateDeviceSetsItsWebAddresses(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Host: "hall.local"})
	put := func(body map[string]any) int {
		body["host"] = "hall.local"
		return a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID), body).Code
	}
	want := model.URLList{"http://cam/a.jpg", "https://cam/b.jpg"}

	require.Equal(t, http.StatusOK, put(map[string]any{"image_urls": want}))
	assert.Equal(t, want, a.reload(d).ImageURLs)

	// A client that does not send the field leaves it alone.
	require.Equal(t, http.StatusOK, put(map[string]any{}))
	assert.Equal(t, want, a.reload(d).ImageURLs)

	for _, bad := range []string{"cam/a.jpg", "ftp://cam/a.jpg", "file:///etc/passwd"} {
		assert.Equal(t, http.StatusBadRequest, put(map[string]any{"image_urls": []string{bad}}), bad)
	}
	assert.Equal(t, want, a.reload(d).ImageURLs, "a rejected value changes nothing")

	require.Equal(t, http.StatusOK, put(map[string]any{"image_urls": []string{}}))
	assert.Empty(t, a.reload(d).ImageURLs)
}

func TestDeleteDeviceDropsItsRound(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Gone"})
	img := model.Image{Source: model.SourceGallery}
	require.NoError(t, a.db.Create(&img).Error)
	require.NoError(t, service.RecordServed(a.db, d.ID, "", []uint{img.ID}))

	require.Equal(t, http.StatusOK, a.admin(http.MethodDelete, fmt.Sprintf("/api/devices/%d", d.ID), nil).Code)
	var n int64
	a.db.Model(&model.DeviceRoundImage{}).Count(&n)
	assert.Zero(t, n)
}

func TestDeleteDeviceUnbindsItsTokens(t *testing.T) {
	a := newTestApp(t)
	d, tok := a.device(model.Device{Name: "Gone"})
	rec := a.admin(http.MethodDelete, fmt.Sprintf("/api/devices/%d", d.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)

	var n int64
	a.db.Model(&model.Device{}).Count(&n)
	assert.Zero(t, n)
	var key model.APIKey
	require.NoError(t, a.db.First(&key).Error)
	assert.Nil(t, key.DeviceID, "the token survives, unbound")
	// The unbound token names no frame any more.
	assert.Equal(t, http.StatusNotFound, a.request(http.MethodPost, "/api/device-config/sync", map[string]any{}, tok).Code)
}

func TestRefreshDevicePullsFromTheFrame(t *testing.T) {
	a := newTestApp(t)
	frame := newFakeFrame(t, kitchenInfo)
	d, _ := a.device(model.Device{Name: "Placeholder", Host: hostOf(frame.srv), ConfigUndelivered: true})

	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/refresh", d.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := a.reload(d)
	assert.Equal(t, "Kitchen", got.Name)
	assert.Equal(t, 1200, got.Width)
	assert.Equal(t, "portrait", got.Orientation)
	assert.Equal(t, "gc16", got.DisplayType)
	assert.False(t, got.ConfigUndelivered)

	off, _ := a.device(model.Device{Name: "Off", Host: "127.0.0.1:1"})
	rec = a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/refresh", off.ID), nil)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())

	rec = a.admin(http.MethodPost, "/api/devices/999/refresh", nil)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Contains(t, rec.Body.String(), "device not found")
}

func TestPushToDeviceSendsAGalleryPhoto(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	frame := newFakeFrame(t, `{"device_name":"F","width":64,"height":40,"version":"2.20.0"}`)
	d, _ := a.device(model.Device{Host: hostOf(frame.srv), Width: 64, Height: 40})
	photo := a.uploadPhoto(128, 80)

	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": photo})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, frame.pushed(), 1)
	assert.NotEmpty(t, frame.pushed()[0])
	_, err := png.DecodeConfig(bytes.NewReader(frame.pushed()[0]))
	assert.Error(t, err, "firmware 2.6.1 and later is sent the compressed panel format, not PNG")
	_, err = jpeg.DecodeConfig(bytes.NewReader(frame.thumbs[0]))
	assert.NoError(t, err, "a JPEG thumbnail goes along")
}

// A frame whose panel dithers on its own reports it in system info on the
// push, and is sent full-color PNG even on firmware that takes epdgz.
func TestPushToDeviceSendsFullColorToAPanelThatDithers(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	frame := newFakeFrame(t, `{"device_name":"F","width":64,"height":40,"version":"2.20.0","display_type":"skip-dithering"}`)
	d, _ := a.device(model.Device{Host: hostOf(frame.srv), Width: 64, Height: 40, DisplayType: "spectra6"})
	photo := a.uploadPhoto(128, 80)

	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": photo})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, frame.pushed(), 1)
	img := decodePNG(t, frame.pushed()[0])
	assert.Equal(t, image.Rect(0, 0, 64, 40), img.Bounds())
	assert.Equal(t, "skip-dithering", a.reload(d).DisplayType, "picked up from system info")
}

// An unknown display type in system info leaves the stored one alone.
func TestPushToDeviceIgnoresAnUnknownDisplayType(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	frame := newFakeFrame(t, `{"device_name":"F","width":64,"height":40,"version":"2.20.0","display_type":"rgb"}`)
	d, _ := a.device(model.Device{Host: hostOf(frame.srv), Width: 64, Height: 40, DisplayType: "gc16"})
	photo := a.uploadPhoto(128, 80)

	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": photo})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "gc16", a.reload(d).DisplayType)
}

func TestPushToDeviceFetchesRemotePhotos(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	frame := newFakeFrame(t, `{"device_name":"F","width":64,"height":40,"version":"2.0.0"}`)
	d, _ := a.device(model.Device{Host: hostOf(frame.srv), Width: 64, Height: 40})
	var jpg bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 100, 60)), nil))
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Write(jpg.Bytes())
	}))
	defer remote.Close()

	img := model.Image{Source: model.SourcePexels, FilePath: remote.URL + "/p.jpg"}
	require.NoError(t, a.db.Create(&img).Error)
	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": img.ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	pushed := frame.pushed()
	require.Len(t, pushed, 1)
	cfg, err := png.DecodeConfig(bytes.NewReader(pushed[0]))
	require.NoError(t, err, "firmware before 2.6.1 is sent a PNG")
	assert.Equal(t, [2]int{64, 40}, [2]int{cfg.Width, cfg.Height}, "sized to the panel")

	missing := model.Image{Source: model.SourcePexels, FilePath: remote.URL + "/missing.jpg"}
	require.NoError(t, a.db.Create(&missing).Error)
	rec = a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": missing.ID})
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Contains(t, rec.Body.String(), "status 404")
}

// What a push would show can be seen before it, also of a photo that isn't on
// the server.
func TestPreviewPush(t *testing.T) {
	needsChrome(t)
	a := newTestApp(t)
	page, err := service.SavePage(a.db, 0, "Mine", widget.LayoutDashboard, "", nil, []model.PageItem{
		{ID: "a", Zone: "cards", Widget: widget.Photo},
		{ID: "b", Zone: "cards", Widget: widget.Date},
	})
	require.NoError(t, err)
	d, _ := a.device(model.Device{Width: 800, Height: 480, Source: model.SourcePage, PageID: &page.ID})
	require.NoError(t, a.db.Create(&model.PageSetup{DeviceID: d.ID, PageID: page.ID, Spots: map[string]model.Spot{
		"a": {Settings: map[string]any{"photos": map[string]any{"source": "gallery"}}}}}).Error)
	photo := a.uploadPhoto(80, 48)
	ask := func(path string, body map[string]any) (int, string, string) {
		rec := a.admin(http.MethodPost, path, body)
		got := decodeJSON[struct {
			Page  string
			Image []byte
		}](t, rec)
		return rec.Code, got.Page, http.DetectContentType(got.Image)
	}
	of := func(id uint) string { return fmt.Sprintf("/api/devices/%d/push/preview", id) }
	var file bytes.Buffer
	require.NoError(t, jpeg.Encode(&file, image.NewGray(image.Rect(0, 0, 60, 40)), nil))
	for _, body := range []map[string]any{{"image_id": photo}, {"image_id": photo, "schedule_id": ""}, {"photo": file.Bytes()}} {
		code, name, kind := ask(of(d.ID), body)
		assert.Equal(t, http.StatusOK, code)
		assert.Equal(t, "Mine", name)
		assert.Equal(t, "image/jpeg", kind)
	}
	plain, _ := a.device(model.Device{Name: "Plain", Host: "plain.local", Width: 800, Height: 480, Source: model.SourceGallery})
	code, name, _ := ask(of(plain.ID), map[string]any{"image_id": photo})
	assert.Equal(t, http.StatusOK, code)
	assert.Empty(t, name)

	for _, bad := range []struct {
		path string
		body map[string]any
		want int
	}{
		{"/api/devices/x/push/preview", map[string]any{"image_id": photo}, http.StatusBadRequest},
		{of(99), map[string]any{"image_id": photo}, http.StatusNotFound},
		{of(d.ID), map[string]any{"image_id": 99}, http.StatusNotFound},
		{of(d.ID), map[string]any{}, http.StatusBadRequest},
		{of(d.ID), map[string]any{"photo": []byte("no")}, http.StatusBadRequest},
	} {
		code, _, _ := ask(bad.path, bad.body)
		assert.Equal(t, bad.want, code, bad.path)
	}
}

func TestPushToDeviceErrors(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Host: "127.0.0.1:1"})
	gone := model.Image{Source: model.SourceGallery, FilePath: "/nonexistent/photo.jpg"}
	empty := model.Image{Source: model.SourceGallery}
	badSyno := model.Image{Source: model.SourceSynologyPhotos, ExternalID: "not-a-number"}
	path := filepath.Join(t.TempDir(), "here.jpg")
	require.NoError(t, os.WriteFile(path, nil, 0o644))
	here := model.Image{Source: model.SourceGallery, FilePath: path}
	require.NoError(t, a.db.Create(&here).Error)
	require.NoError(t, a.db.Create(&gone).Error)
	require.NoError(t, a.db.Create(&empty).Error)
	require.NoError(t, a.db.Create(&badSyno).Error)

	cases := []struct {
		name string
		path string
		body any
		want int
		msg  string
	}{
		{"bad device id", "/api/devices/x/push", map[string]any{"image_id": 1}, http.StatusBadRequest, "invalid device id"},
		{"no image id", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{}, http.StatusBadRequest, "image_id required"},
		{"malformed", fmt.Sprintf("/api/devices/%d/push", d.ID), "{", http.StatusBadRequest, "invalid request"},
		{"unknown image", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": 999}, http.StatusNotFound, "image not found"},
		{"page without a place", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": empty.ID, "page_id": 1}, http.StatusBadRequest, "go together"},
		{"place without a page", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": empty.ID, "item": "photo"}, http.StatusBadRequest, "go together"},
		{"no such photo there", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": here.ID, "page_id": 1, "item": "date"}, http.StatusBadRequest, "no such photo"},
		{"no such page", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": here.ID, "page_id": 99, "item": "photo"}, http.StatusNotFound, ""},
		{"file gone", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": gone.ID}, http.StatusNotFound, "not found on server"},
		{"no path", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": empty.ID}, http.StatusNotFound, "not found on server"},
		{"bad synology id", fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": badSyno.ID}, http.StatusInternalServerError, "invalid synology photo id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := a.admin(http.MethodPost, tc.path, tc.body)
			assert.Equal(t, tc.want, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), tc.msg)
		})
	}
}

func TestPushToUnreachableDeviceIs503(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	d, _ := a.device(model.Device{Host: "127.0.0.1:1", Width: 64, Height: 40})
	photo := a.uploadPhoto(64, 40)
	rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": photo})
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Device is not reachable")
}

func TestPushSaysWhyTheFrameRefused(t *testing.T) {
	requireConverter(t)
	a := newTestApp(t)
	frame := newFakeFrame(t, `{"device_name":"F","width":64,"height":40,"version":"2.20.0"}`)
	d, _ := a.device(model.Device{Host: hostOf(frame.srv), Width: 64, Height: 40})
	photo := a.uploadPhoto(64, 40)
	for _, tc := range []struct {
		name, body string
		status     int
		want       int
		msg        string
	}{
		{"installing an update", `{"status":"busy","message":"Installing a firmware update, try again in a minute"}`,
			http.StatusServiceUnavailable, http.StatusServiceUnavailable,
			"The frame couldn't show the photo: Installing a firmware update, try again in a minute"},
		{"plain text", "Not enough storage for the file", http.StatusInternalServerError, http.StatusInternalServerError,
			"The frame couldn't show the photo: Not enough storage for the file"},
		{"no reason", "", http.StatusInternalServerError, http.StatusInternalServerError,
			"push failed: failed to push to device: device returned status: 500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame.refuseStatus, frame.refuseBody = tc.status, tc.body
			rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/push", d.ID), map[string]any{"image_id": photo})
			assert.Equal(t, tc.want, rec.Code)
			var got struct{ Error string }
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			assert.Equal(t, tc.msg, got.Error)
		})
	}
}

func TestDeviceAlbumBindings(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{})
	conn := model.Connection{Source: model.SourceImmich, Name: "NAS", Enabled: true}
	require.NoError(t, a.db.Create(&conn).Error)
	trip := model.Album{Source: model.SourceImmich, ConnectionID: &conn.ID, ExternalID: "t", Name: "Trip", SyncEnabled: true}
	pets := model.Album{Source: model.SourceImmich, ConnectionID: &conn.ID, ExternalID: "p", Name: "Pets"}
	family := model.Album{Source: model.SourceGallery, Name: "Family"}
	for _, al := range []*model.Album{&trip, &pets, &family} {
		require.NoError(t, a.db.Create(al).Error)
	}

	put := func(body any) *httptest.ResponseRecorder {
		return a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d/albums", d.ID), body)
	}
	get := func(q string) []uint {
		rec := a.admin(http.MethodGet, fmt.Sprintf("/api/devices/%d/albums%s", d.ID, q), nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeJSON[struct {
			AlbumIDs []uint `json:"album_ids"`
		}](t, rec).AlbumIDs
	}

	require.Equal(t, http.StatusOK, put(map[string]any{"source": model.SourceImmich, "album_ids": []uint{trip.ID, pets.ID}}).Code)
	require.Equal(t, http.StatusOK, put(map[string]any{"source": model.SourceGallery, "album_ids": []uint{family.ID}}).Code)
	assert.ElementsMatch(t, []uint{trip.ID, pets.ID}, get("?source=immich"))
	assert.ElementsMatch(t, []uint{trip.ID, pets.ID, family.ID}, get(""))

	// Replacing one source's binding leaves the other source's alone.
	require.Equal(t, http.StatusOK, put(map[string]any{"source": model.SourceImmich, "album_ids": []uint{pets.ID}}).Code)
	assert.ElementsMatch(t, []uint{pets.ID, family.ID}, get(""))

	rec := put(map[string]any{"source": model.SourceGallery, "album_ids": []uint{trip.ID}})
	assert.Equal(t, http.StatusBadRequest, rec.Code, "an album of another source is refused")
	assert.ElementsMatch(t, []uint{family.ID}, get("?source=gallery"), "a refused update changes nothing")
	assert.Equal(t, http.StatusBadRequest, put(map[string]any{"album_ids": []uint{}}).Code)
	assert.Equal(t, http.StatusBadRequest, put("{").Code)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, "/api/devices/x/albums", nil).Code)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPut, "/api/devices/x/albums", map[string]any{"source": "gallery"}).Code)
}

func TestListAlbumsFiltersAndNamesConnections(t *testing.T) {
	a := newTestApp(t)
	conn := model.Connection{Source: model.SourceImmich, Name: "NAS", Enabled: true}
	require.NoError(t, a.db.Create(&conn).Error)
	synced := model.Album{Source: model.SourceImmich, ConnectionID: &conn.ID, ExternalID: "s", Name: "B synced", SyncEnabled: true}
	idle := model.Album{Source: model.SourceImmich, ConnectionID: &conn.ID, ExternalID: "i", Name: "A idle"}
	require.NoError(t, a.db.Create(&synced).Error)
	require.NoError(t, a.db.Create(&idle).Error)
	img := model.Image{Source: model.SourceImmich, ExternalID: "x", ConnectionID: &conn.ID}
	require.NoError(t, a.db.Create(&img).Error)
	require.NoError(t, a.db.Create(&model.ImageAlbumMembership{ImageID: img.ID, AlbumID: synced.ID}).Error)

	list := func(q string) []model.Album {
		rec := a.admin(http.MethodGet, "/api/albums"+q, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeJSON[[]model.Album](t, rec)
	}
	all := list(fmt.Sprintf("?source=immich&connection_id=%d", conn.ID))
	require.Len(t, all, 2)
	assert.Equal(t, "A idle", all[0].Name, "ordered by name")
	assert.Equal(t, "NAS", all[0].ConnectionName)
	assert.Equal(t, 0, all[0].AssetCount)
	assert.Equal(t, 1, all[1].AssetCount)

	onlySynced := list("?synced=true")
	require.Len(t, onlySynced, 1)
	assert.Equal(t, synced.ID, onlySynced[0].ID)

	assert.Empty(t, list("?source=gallery"))
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, "/api/albums?connection_id=x", nil).Code)
}

func TestListDevicesHidesPasswords(t *testing.T) {
	a := newTestApp(t)
	a.device(model.Device{Name: "Locked", HTTPPassword: "hunter2"})
	rec := a.admin(http.MethodGet, "/api/devices", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "hunter2")
	devs := decodeJSON[[]model.Device](t, rec)
	require.Len(t, devs, 1)
	assert.True(t, devs[0].HTTPPasswordSet)
}

func TestDevicesReportTheFramesID(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Host: "hall.local", OTADeviceID: "907069115790"})
	a.device(model.Device{Name: "Old"})

	ids := map[string]string{}
	for _, d := range decodeJSON[[]model.Device](t, a.admin(http.MethodGet, "/api/devices", nil)) {
		ids[d.Name] = d.FrameID
	}
	assert.Equal(t, map[string]string{"Hall": "907069115790", "Old": ""}, ids)

	// Another address may be another frame, and a client can't set the ID
	rec := a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID),
		map[string]any{"name": "Hall", "host": "other.local", "frame_id": "x"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeJSON[model.Device](t, rec).FrameID)
	assert.Empty(t, a.reload(d).FrameID)
}

// A frame added while it slept has no ID until it is synced awake. One stored
// is not replaced: the address may have moved to another frame.
func TestRefreshLearnsTheFramesID(t *testing.T) {
	a := newTestApp(t)
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/system-info" {
			io.WriteString(w, `{"device_name":"Hall","device_id":"aabbccd1a2b3","width":800,"height":480}`)
			return
		}
		io.WriteString(w, `{}`)
	}))
	defer frame.Close()
	host := strings.TrimPrefix(frame.URL, "http://")
	for stored, want := range map[string]string{"": "aabbccd1a2b3", "original": "original"} {
		d, _ := a.device(model.Device{Name: "Hall", Host: host, OTADeviceID: stored})
		rec := a.admin(http.MethodPost, fmt.Sprintf("/api/devices/%d/refresh", d.ID), nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, want, decodeJSON[model.Device](t, rec).FrameID)
		assert.Equal(t, want, a.reload(d).FrameID)
	}
}
