package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/db"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

// testApp is the server as main wires it -- every service, the real route
// table and its auth middleware -- on a freshly migrated SQLite file. Tests
// drive it over HTTP the way the dashboard and the frames do.
type testApp struct {
	t        *testing.T
	e        *echo.Echo
	db       *gorm.DB
	auth     *service.AuthService
	settings *service.SettingsService
	conns    *service.ConnectionManager
	devices  *DeviceHandler
	images   *ImageHandler
	waker    *service.FrameWaker
	dataDir  string
	hub      *fakeHub
	// token is the admin's login session.
	token string
}

// backendRoot is the directory the server runs from (db/migrations lives
// under it).
func backendRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	blockExternalHTTP(t, nil)

	t.Chdir(backendRoot(t))
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "photoframe.db")
	database, err := db.Init(dbPath)
	require.NoError(t, err)
	require.NoError(t, db.Migrate(database, dbPath))
	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })

	dataDir := filepath.Join(dir, "data")
	service.SetThumbnailDir(filepath.Join(dataDir, "thumbnails"))
	settings := service.NewSettingsService(database)
	auth := service.NewAuthService(database, "test-jwt-secret")
	processor := service.NewProcessorService()
	weatherClient := weather.NewClient()
	picker := service.NewPickerService(database, dataDir)
	conns := service.NewConnectionManager(database, settings, service.NewCalendarConfigProvider(settings), picker)
	conns.Start()
	painter := widget.NewPainter()
	painter.Unguarded = true
	t.Cleanup(painter.Close)
	pages := service.NewPagePainter(painter, weatherClient, conns, settings.HomeAssistantClient)
	generative := service.NewGenerativeService(database)

	sources := imagesource.NewRegistry()
	sources.Register(service.NewGallerySource(database, dataDir))
	sources.Register(service.NewImmichSource(database, conns))
	sources.Register(service.NewNextcloudSource(database, conns))
	sources.Register(service.NewGooglePhotosSource(database, dataDir))
	sources.Register(service.NewSynologyPhotosSource(database, conns))
	sources.Register(service.NewTopicSourcePlugin(database, model.SourceUnsplash))
	sources.Register(service.NewTopicSourcePlugin(database, model.SourcePexels))
	sources.Register(service.NewURLProxySource())
	ai := service.NewAIGenerationService(settings)
	sources.Register(service.NewAIGenerationSource(ai))
	sources.Register(service.NewFractalSource(generative))
	sources.Register(service.NewDLASource(generative))

	// No Bluetooth, and no waiting for frames that aren't there
	waker := service.NewFrameWaker(func(context.Context, string, string) error { return btwake.ErrUnavailable })
	waker.ProbeLimit, waker.OnlineLimit = 50*time.Millisecond, 2*time.Second
	pictures := service.NewFramePictures(dataDir)
	devices := service.NewDeviceService(service.DeviceServiceDeps{
		DB: database, Settings: settings, Processor: processor, Pages: pages,
		Waker: waker, Pictures: pictures,
	})
	telegram := service.NewTelegramService(database, dataDir, settings, devices)

	images := NewImageHandler(ImageHandlerDeps{
		Settings: settings, Pages: pages, Processor: processor,
		Sources: sources, Weather: weatherClient,
		Auth: auth, Waker: waker, DB: database, DataDir: dataDir, Pictures: pictures, Conns: conns,
	})
	pages.UsePhotos(database, sources)
	deviceHandler := NewDeviceHandler(devices, conns, database)
	library := widget.OpenLibrary(filepath.Join(dataDir, "widgets"))
	widget.Use(library)
	t.Cleanup(func() { widget.Use(nil) })
	hub := newFakeHub(t)
	gitHub := service.GitHubWidgetsAt(hub.URL, hub.URL)
	e := echo.New()
	RegisterRoutes(e, auth, Routes{
		Settings:    NewHandler(settings, telegram),
		Auth:        NewAuthHandler(auth, settings),
		Devices:     deviceHandler,
		Connections: NewConnectionsHandler(conns),
		Google:      NewGoogleHandler(conns),
		Gallery:     NewGalleryHandler(database, conns, dataDir),
		Images:      images,
		AI:          NewAIHandler(ai),
		Pages:       NewPagesHandler(database, settings.HomeAssistantClient, auth, conns),
		Widgets:     NewWidgetsHandler(database, library, gitHub, pages),
	})

	a := &testApp{t: t, e: e, db: database, auth: auth, settings: settings, conns: conns, images: images, devices: deviceHandler, waker: waker,
		dataDir: dataDir, hub: hub}
	rec := a.request(http.MethodPost, "/api/auth/register", map[string]string{"username": "admin", "password": "pw"}, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	a.token = decodeJSON[map[string]string](t, rec)["token"]
	require.NotEmpty(t, a.token)
	return a
}

// request sends one request with an optional bearer token. body is JSON
// encoded unless it is already a *bytes.Buffer, a string or nil.
func (a *testApp) request(method, path string, body any, token string, headers ...string) *httptest.ResponseRecorder {
	a.t.Helper()
	var r io.Reader
	contentType := echo.MIMEApplicationJSON
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	case multipartBody:
		r = b.buf
		contentType = b.contentType
	default:
		data, err := json.Marshal(b)
		require.NoError(a.t, err)
		r = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, path, r)
	if r != nil {
		req.Header.Set(echo.HeaderContentType, contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	a.e.ServeHTTP(rec, req)
	return rec
}

// admin sends a request as the logged-in admin.
func (a *testApp) admin(method, path string, body any, headers ...string) *httptest.ResponseRecorder {
	a.t.Helper()
	return a.request(method, path, body, a.token, headers...)
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v), rec.Body.String())
	return v
}

// device stores a device row and returns it with a device token bound to it.
func (a *testApp) device(d model.Device) (model.Device, string) {
	a.t.Helper()
	if d.Name == "" {
		d.Name = "Frame"
	}
	if d.Width == 0 {
		d.Width, d.Height = 800, 480
	}
	require.NoError(a.t, a.db.Create(&d).Error)
	var user model.User
	require.NoError(a.t, a.db.First(&user).Error)
	tok, err := a.auth.GenerateDeviceToken(user.ID, user.Username, d.Name, &d.ID)
	require.NoError(a.t, err)
	return d, tok
}

func (a *testApp) reload(d model.Device) model.Device {
	a.t.Helper()
	var out model.Device
	require.NoError(a.t, a.db.First(&out, d.ID).Error)
	return out
}

type multipartBody struct {
	buf         *bytes.Buffer
	contentType string
}

// upload builds a multipart body with one file and extra form fields.
func upload(t *testing.T, filename string, data []byte, fields map[string]string) multipartBody {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		require.NoError(t, w.WriteField(k, v))
	}
	if data != nil {
		fw, err := w.CreateFormFile("file", filename)
		require.NoError(t, err)
		_, err = fw.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return multipartBody{buf: &buf, contentType: w.FormDataContentType()}
}

// gradientPNG is a w x h image with a horizontal gray ramp, so dithering has
// something to do.
func gradientPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(x * 255 / max(w-1, 1))
			img.Set(x, y, color.RGBA{v, uint8(255 - int(v)), uint8(y * 255 / max(h-1, 1)), 255})
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}

// uploadPhoto adds a gallery photo through the API and returns its id.
func (a *testApp) uploadPhoto(w, h int) uint {
	a.t.Helper()
	rec := a.admin(http.MethodPost, "/api/gallery/upload", upload(a.t, "p.png", gradientPNG(a.t, w, h), nil))
	require.Equal(a.t, http.StatusCreated, rec.Code, rec.Body.String())
	return uint(decodeJSON[map[string]any](a.t, rec)["id"].(float64))
}

// requireConverter skips a test that needs the epaper-image-convert CLI.
func requireConverter(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("epaper-image-convert"); err != nil {
		t.Skip("epaper-image-convert not on PATH")
	}
}

// hostOf is the host:port a frame registered at srv is stored with.
func hostOf(srv *httptest.Server) string {
	return strings.TrimPrefix(srv.URL, "http://")
}

// blockExternalHTTP routes requests made through http.DefaultTransport
// (weather, topic searches, remote image downloads) to the fakes named in
// fakes (by host), lets loopback through, and fails everything else, so no
// test reaches a real third-party service.
func blockExternalHTTP(t *testing.T, fakes map[string]*httptest.Server) {
	t.Helper()
	base, ok := http.DefaultTransport.(*guardTransport)
	if ok {
		for host, srv := range fakes {
			base.fakes[host] = srv
		}
		return
	}
	g := &guardTransport{base: http.DefaultTransport, fakes: map[string]*httptest.Server{}}
	for host, srv := range fakes {
		g.fakes[host] = srv
	}
	http.DefaultTransport = g
	t.Cleanup(func() { http.DefaultTransport = g.base })
}

type guardTransport struct {
	base  http.RoundTripper
	fakes map[string]*httptest.Server
}

func (g *guardTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if srv, ok := g.fakes[r.URL.Host]; ok {
		u, _ := url.Parse(srv.URL)
		r2 := r.Clone(r.Context())
		r2.URL.Scheme, r2.URL.Host, r2.Host = u.Scheme, u.Host, u.Host
		return g.base.RoundTrip(r2)
	}
	if ip := net.ParseIP(r.URL.Hostname()); (ip != nil && ip.IsLoopback()) || r.URL.Hostname() == "localhost" {
		return g.base.RoundTrip(r)
	}
	return nil, fmt.Errorf("test blocked a request to %s", r.URL.Redacted())
}

// eventually polls cond until it holds or the timeout passes.
func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out: " + msg)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
