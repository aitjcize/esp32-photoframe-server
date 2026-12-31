package demo

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

func database(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "demo.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.Setting{}, &model.Device{}, &model.DeviceScheduleBinding{}, &model.PageSetup{}))
	// What Prepare closes is closed for the whole process
	only, transport := photoframe.Only, imageops.Download.Transport
	t.Cleanup(func() {
		photoframe.Only, imageops.Download.Transport = only, transport
		sqlDB, _ := db.DB()
		sqlDB.Close()
	})
	return db
}

func TestFromEnv(t *testing.T) {
	t.Setenv("DEMO_FRAMES", "a.local=127.0.0.1:1, b.local=127.0.0.1:2")
	c, err := FromEnv()
	require.NoError(t, err)
	assert.Nil(t, c, "only a password makes a demo")

	t.Setenv("DEMO_PASSWORD", "pw")
	t.Setenv("DEMO_URL", "https://demo.example/")
	c, err = FromEnv()
	require.NoError(t, err)
	assert.Equal(t, "https://demo.example", c.URL)
	assert.Equal(t, map[string]string{"a.local": "127.0.0.1:1", "b.local": "127.0.0.1:2"}, c.Frames)

	t.Setenv("DEMO_FRAMES", "a.local")
	_, err = FromEnv()
	assert.Error(t, err)
}

func TestPrepareSetsTheAccountOnEveryStart(t *testing.T) {
	db := database(t)
	for _, password := range []string{"first", "second"} {
		require.NoError(t, (&Config{Password: password}).Prepare(db))
		var users []model.User
		require.NoError(t, db.Find(&users).Error)
		require.Len(t, users, 1)
		assert.Equal(t, Username, users[0].Username)
		assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(users[0].Password), []byte(password)))
	}
}

func TestPrepareLeavesARealServerAlone(t *testing.T) {
	db := database(t)
	require.NoError(t, db.Create(&model.User{Username: "owner", Password: "hash"}).Error)
	assert.ErrorContains(t, (&Config{Password: "pw"}).Prepare(db), "in use")
	var user model.User
	require.NoError(t, db.First(&user).Error)
	assert.Equal(t, "hash", user.Password)
	assert.Nil(t, photoframe.Only)
}

func TestPrepareForgetsThePreparedKeyAndLogins(t *testing.T) {
	db := database(t)
	require.NoError(t, db.Create(&model.Setting{Key: "jwt_secret", Value: "in the image"}).Error)
	require.NoError(t, db.Create(&model.UserSession{UserID: 1}).Error)
	require.NoError(t, (&Config{Password: "pw"}).Prepare(db))
	var settings, sessions int64
	db.Model(&model.Setting{}).Count(&settings)
	db.Model(&model.UserSession{}).Count(&sessions)
	assert.Zero(t, settings)
	assert.Zero(t, sessions)
}

func TestPrepareHasTheFramesAsTheyAreNow(t *testing.T) {
	db := database(t)
	config := `{"rotate_schedules":[{"url":"` + SeedURL + `/image"}]}`
	for _, host := range []string{"up.local", "asleep.local"} {
		require.NoError(t, db.Create(&model.Device{Host: host, DeviceConfig: config, FrameConfig: config}).Error)
	}
	require.NoError(t, db.Create(&model.DeviceScheduleBinding{DeviceID: 1, ScheduleID: "1", Source: "gallery", URL: SeedURL + "/image"}).Error)
	require.NoError(t, db.Create(&model.DeviceScheduleBinding{DeviceID: 2, ScheduleID: "2", Source: "gallery"}).Error)
	require.NoError(t, (&Config{Password: "pw", URL: "https://demo.example", Frames: map[string]string{"up.local": "127.0.0.1:1"}}).Prepare(db))

	var devices []model.Device
	require.NoError(t, db.Order("id").Find(&devices).Error)
	assert.True(t, *devices[0].Online)
	assert.False(t, *devices[1].Online)
	for _, d := range devices {
		assert.Equal(t, `{"rotate_schedules":[{"url":"https://demo.example/image"}]}`, d.DeviceConfig)
		assert.Equal(t, d.DeviceConfig, d.FrameConfig)
		assert.Positive(t, d.BatteryLevel)
	}

	var bindings []model.DeviceScheduleBinding
	require.NoError(t, db.Order("device_id").Find(&bindings).Error)
	assert.Equal(t, "https://demo.example/image", bindings[0].URL)
	assert.Empty(t, bindings[1].URL)

	pictures := service.NewFramePictures(t.TempDir())
	pictures.Keep(devices[1].ID, []byte("picture"), nil, []byte("photo"))
	Pictures(db, pictures)
	assert.WithinDuration(t, *devices[1].SeenAt, *pictures.SentAt(devices[1].ID), time.Second)
	assert.WithinDuration(t, *devices[1].SeenAt, *pictures.PhotoAt(devices[1].ID), time.Second)
}

func TestPrepareClosesTheWaysOut(t *testing.T) {
	reached := false
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.Write([]byte(`{"device_name":"x"}`))
	}))
	defer outside.Close()
	host := strings.TrimPrefix(outside.URL, "http://")

	require.NoError(t, (&Config{Password: "pw", Frames: map[string]string{"up.local": host}}).Prepare(database(t)))

	_, err := imageops.Download.Get(outside.URL)
	assert.Error(t, err)
	_, err = photoframe.NewClient(host).FetchSystemInfo()
	assert.Error(t, err)
	assert.False(t, reached)

	_, err = photoframe.NewClient("up.local").FetchSystemInfo()
	assert.NoError(t, err)
	assert.True(t, reached)
}

func TestAllowed(t *testing.T) {
	frame := "/api/devices/3/frame"
	cases := []struct {
		method, route, path string
		want                bool
	}{
		{"GET", "/api/devices", "/api/devices", true},
		{"GET", googleCallback, googleCallback, false},
		{"POST", "/api/auth/login", "/api/auth/login", true},
		{"POST", "/api/auth/register", "/api/auth/register", false},
		{"POST", "/api/auth/account", "/api/auth/account", false},
		{"POST", "/api/auth/rotate-secret", "/api/auth/rotate-secret", false},
		{"POST", "/api/settings", "/api/settings", false},
		{"POST", "/api/connections", "/api/connections", false},
		{"POST", "/api/ai/generate", "/api/ai/generate", false},
		{"POST", "/api/new-one", "/api/new-one", false},
		{"PATCH", frameRoute, frame + "/api/config", true},
		{"POST", frameRoute, frame + "/api/display-image", true},
		{"POST", frameRoute, frame + "/api/factory-reset", false},
		{"POST", frameRoute, frame + "/api/sleep", false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, allowed(tc.method, tc.route, tc.path), "%s %s", tc.method, tc.path)
	}
}

func TestProtect(t *testing.T) {
	db := database(t)
	e := echo.New()
	e.POST("/api/settings", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	e.POST("/api/gallery/upload", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	(&Config{}).Protect(e, db)
	post := func(path string, size int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("x"))
		req.ContentLength = size
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := post("/api/settings", 1)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "demo server")
	assert.Equal(t, http.StatusOK, post("/api/gallery/upload", 1).Code)
	assert.Equal(t, http.StatusRequestEntityTooLarge, post("/api/gallery/upload", maxBody+1).Code)
}

func TestProtectKeepsFramesWithoutAPassword(t *testing.T) {
	e := echo.New()
	got := ""
	e.Any(frameRoute, func(c echo.Context) error {
		body, err := io.ReadAll(c.Request().Body)
		got = string(body)
		if err != nil {
			return c.NoContent(http.StatusBadRequest)
		}
		return c.NoContent(http.StatusOK)
	})
	(&Config{}).Protect(e, database(t))
	patch := func(body string) int {
		got = ""
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/devices/1/frame/api/config", strings.NewReader(body)))
		return rec.Code
	}
	assert.Equal(t, http.StatusForbidden, patch(`{"http_password":"x"}`))
	assert.Equal(t, http.StatusForbidden, patch(`{"device_name":"a","HTTP_Password":"x"}`))
	assert.Empty(t, got)
	assert.Equal(t, http.StatusOK, patch(`{"device_name":"a"}`))
	assert.Equal(t, `{"device_name":"a"}`, got)
}
