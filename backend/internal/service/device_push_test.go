package service

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

// pushFrame accepts image pushes and reports sysInfo.
type pushFrame struct {
	srv     *httptest.Server
	mu      sync.Mutex
	sysInfo string
	status  int // for /api/system-info; 0 = 200
	images  [][]byte
}

func newPushFrame(t *testing.T, sysInfo string) *pushFrame {
	t.Helper()
	f := &pushFrame{sysInfo: sysInfo}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/system-info":
			if f.status != 0 {
				w.WriteHeader(f.status)
				return
			}
			w.Write([]byte(f.sysInfo))
		case "/api/display-image":
			require.NoError(t, r.ParseMultipartForm(16<<20))
			file, _, err := r.FormFile("image")
			require.NoError(t, err)
			data, _ := io.ReadAll(file)
			f.mu.Lock()
			f.images = append(f.images, data)
			f.mu.Unlock()
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *pushFrame) pushed() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.images...)
}

func pushService(t *testing.T, painter *widget.Painter) (*DeviceService, *gorm.DB) {
	t.Helper()
	db := setupGoogleDB(t)
	require.NoError(t, db.AutoMigrate(&model.Setting{}))
	return NewDeviceService(DeviceServiceDeps{
		DB: db, Processor: NewProcessorService(), Pages: NewPagePainter(painter, weather.NewClient(), nil, nil),
	}), db
}

func writePNG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Pix[(y*w+x)*4], img.Pix[(y*w+x)*4+3] = uint8(x*255/w), 255
		}
	}
	path := filepath.Join(t.TempDir(), "photo.png")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, img))
	require.NoError(t, f.Close())
	return path
}

func requireCLI(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("epaper-image-convert"); err != nil {
		t.Skip("epaper-image-convert not on PATH")
	}
}

func TestPushToDeviceFormatsForTheFirmware(t *testing.T) {
	requireCLI(t)
	cases := []struct {
		name    string
		sysInfo string
		wantPNG bool
	}{
		{"new firmware gets epdgz", `{"version":"2.20.0"}`, false},
		{"old firmware gets PNG", `{"version":"2.5.0"}`, true},
		{"a frame without a version that takes epdgz gets it", `{"image_accept":"application/x-epdgz, image/png;q=0.9"}`, false},
		{"a frame that asks for PNG gets it", `{"version":"2.26.0","image_accept":"image/png"}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			frame := newPushFrame(t, tc.sysInfo)
			svc, db := pushService(t, nil)
			dev := model.Device{
				Name: "F", Host: strings.TrimPrefix(frame.srv.URL, "http://"), Width: 64, Height: 40, Orientation: "portrait",
				DeviceProcessingSettings: `{"exposure":1.1,"scaleMode":"fit"}`,
				DeviceColorPalette:       `{"black":{"r":0,"g":0,"b":0}}`,
			}
			require.NoError(t, db.Create(&dev).Error)

			require.NoError(t, svc.PushToDevice(context.Background(), dev.ID, nil, writePNG(t, 80, 50), PhotoTaken{}))
			pushed := frame.pushed()
			require.Len(t, pushed, 1)
			_, err := png.Decode(bytes.NewReader(pushed[0]))
			assert.Equal(t, tc.wantPNG, err == nil)
		})
	}
}

func TestPushToDeviceToleratesBadStoredSettings(t *testing.T) {
	requireCLI(t)
	frame := newPushFrame(t, `{"version":"2.0.0"}`)
	svc, db := pushService(t, nil)
	dev := model.Device{Name: "F", Host: strings.TrimPrefix(frame.srv.URL, "http://"),
		DeviceProcessingSettings: `{oops`, DeviceColorPalette: `[`}
	require.NoError(t, db.Create(&dev).Error)
	require.NoError(t, svc.PushToDevice(context.Background(), dev.ID, nil, writePNG(t, 40, 24), PhotoTaken{}))
	require.Len(t, frame.pushed(), 1)
	img, err := png.Decode(bytes.NewReader(frame.pushed()[0]))
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 800, 480), img.Bounds(), "a device without a size gets 800x480")
}

func TestPushToDeviceErrors(t *testing.T) {
	svc, db := pushService(t, nil)
	refusing := newPushFrame(t, "")
	refusing.status = http.StatusUnauthorized
	notImage := filepath.Join(t.TempDir(), "x.png")
	require.NoError(t, os.WriteFile(notImage, []byte("nope"), 0o644))

	devAt := func(host string) uint {
		d := model.Device{Name: "F", Host: host, Width: 64, Height: 40}
		require.NoError(t, db.Create(&d).Error)
		return d.ID
	}
	cases := []struct {
		name string
		id   uint
		path string
		msg  string
	}{
		{"unknown device", 999, writePNG(t, 4, 4), "device not found"},
		{"frame refuses the password", devAt(strings.TrimPrefix(refusing.srv.URL, "http://")), writePNG(t, 4, 4), "failed to push to device"},
		{"missing file", devAt("127.0.0.1:1"), "/nonexistent.png", "failed to open image"},
		{"not an image", devAt("127.0.0.1:1"), notImage, "failed to decode image"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.ErrorContains(t, svc.PushToDevice(context.Background(), tc.id, nil, tc.path, PhotoTaken{}), tc.msg)
		})
	}
	assert.Empty(t, refusing.pushed(), "nothing is rendered or sent to a frame that refused")
}

func TestPushToUnreachableDevice(t *testing.T) {
	requireCLI(t)
	svc, db := pushService(t, nil)
	d := model.Device{Name: "F", Host: "127.0.0.1:1", Width: 64, Height: 40}
	require.NoError(t, db.Create(&d).Error)
	assert.ErrorContains(t, svc.PushToDevice(context.Background(), d.ID, nil, writePNG(t, 64, 40), PhotoTaken{}), "not reachable")
}

// "Show on frame" shows the photo's date, as a photo the frame fetches does.
func TestPushToDeviceShowsThePhotoDate(t *testing.T) {
	requireCLI(t)
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("no Chrome/Chromium for the renderer")
	}
	painter := widget.NewPainter()
	defer painter.Close()
	frame := newPushFrame(t, `{"version":"2.0.0"}`)
	svc, db := pushService(t, painter)
	d := model.Device{Name: "F", Host: strings.TrimPrefix(frame.srv.URL, "http://"), Width: 480, Height: 288,
		ShowPhotoDate: true, Layout: model.LayoutPhotoOverlay}
	require.NoError(t, db.Create(&d).Error)

	path := writePNG(t, 480, 288)
	at := time.Date(2024, 5, 6, 23, 30, 0, 0, time.UTC)
	other := at.AddDate(0, 0, 1)
	for _, taken := range []PhotoTaken{{}, {At: &at, Local: true}, {At: &other, Local: true}} {
		require.NoError(t, svc.PushToDevice(context.Background(), d.ID, nil, path, taken))
	}
	sent := frame.pushed()
	require.Len(t, sent, 3)
	assert.NotEqual(t, sent[0], sent[1], "the date is drawn")
	assert.NotEqual(t, sent[1], sent[2], "and it is the photo's")
}

func TestPushToDeviceRendersTheOverlay(t *testing.T) {
	requireCLI(t)
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("no Chrome/Chromium for the renderer")
	}
	weatherAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "25.000000", r.URL.Query().Get("latitude"))
		w.Write([]byte(`{"timezone":"Asia/Taipei","current_weather":{"temperature":28.5,"weathercode":1,"time":"2025-01-01T10:00"},"hourly":{"time":["2025-01-01T10:00"],"relativehumidity_2m":[70],"weathercode":[1]}}`))
	}))
	defer weatherAPI.Close()
	fakeHosts(t, map[string]*httptest.Server{"api.open-meteo.com": weatherAPI})

	painter := widget.NewPainter()
	defer painter.Close()
	frame := newPushFrame(t, `{"version":"2.0.0"}`)
	svc, db := pushService(t, painter)
	d := model.Device{Name: "F", Host: strings.TrimPrefix(frame.srv.URL, "http://"), Width: 160, Height: 96,
		ShowDate: true, ShowWeather: true, WeatherLat: 25, WeatherLon: 121, Layout: model.LayoutSidePanel}
	require.NoError(t, db.Create(&d).Error)

	require.NoError(t, svc.PushToDevice(context.Background(), d.ID, nil, writePNG(t, 80, 48), PhotoTaken{}))
	require.Len(t, frame.pushed(), 1)
	img, err := png.Decode(bytes.NewReader(frame.pushed()[0]))
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 160, 96), img.Bounds())
}

// A photo sent to a frame is cropped to its face, as one it fetches is, unless
// the frame shows whole photos.
func TestPushToDeviceKeepsTheFace(t *testing.T) {
	requireCLI(t)
	f, err := os.Open("../../pkg/faces/testdata/portrait.jpg")
	require.NoError(t, err)
	defer f.Close()
	face, _, err := image.Decode(f)
	require.NoError(t, err)
	photo := image.NewRGBA(image.Rect(0, 0, 400, 1200))
	draw.Draw(photo, photo.Bounds(), image.NewUniform(color.RGBA{0, 0, 255, 255}), image.Point{}, draw.Src)
	draw.Draw(photo, image.Rect(0, 0, 400, 400), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(photo, image.Rect(100, 40, 300, 300), face, image.Pt(100, 0), draw.Src)
	path := filepath.Join(t.TempDir(), "tall.png")
	out, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(out, photo))
	require.NoError(t, out.Close())

	for mode, want := range map[string]color.RGBA{
		"cover": {255, 0, 0, 255}, "": {255, 0, 0, 255}, "fit": {255, 255, 255, 255},
	} {
		frame := newPushFrame(t, `{"version":"2.5.0"}`)
		svc, db := pushService(t, nil)
		dev := model.Device{Name: "F", Host: strings.TrimPrefix(frame.srv.URL, "http://"), Width: 160, Height: 96, DisplayMode: mode}
		require.NoError(t, db.Create(&dev).Error)
		require.NoError(t, svc.PushToDevice(context.Background(), dev.ID, nil, path, PhotoTaken{}))
		require.Len(t, frame.pushed(), 1)
		img, err := png.Decode(bytes.NewReader(frame.pushed()[0]))
		require.NoError(t, err)
		r, g, b, _ := img.At(3, 48).RGBA()
		assert.Equal(t, want, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}, "mode %q", mode)
	}
}
