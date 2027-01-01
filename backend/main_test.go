package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/db"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/demo"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

// migrated opens a fresh database the way main does: Init, then the real
// migrations (relative to the backend directory, where tests run).
func migrated(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "photoframe.db")
	database, err := db.Init(path)
	require.NoError(t, err)
	require.NoError(t, db.Migrate(database, path))
	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB.Close() })
	return database
}

func staticDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "assets"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte("<svg/>"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "assets", "index-abc.js"), []byte("console.log(1)"), 0o644))
	return dir
}

func serve(e *echo.Echo, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestNewAppServesTheSPAAndItsAssets(t *testing.T) {
	t.Setenv("JWT_SECRET", "env-secret")
	e, _ := newApp(migrated(t), "photoframe.db", t.TempDir(), staticDir(t))

	cases := []struct {
		name       string
		path       string
		wantCode   int
		wantBody   string
		wantCache  string
		wantNoType bool
	}{
		{"index", "/", http.StatusOK, "<html>app</html>", "no-cache", false},
		{"SPA fallback", "/settings/devices", http.StatusOK, "<html>app</html>", "no-cache", false},
		{"hashed asset", "/assets/index-abc.js", http.StatusOK, "console.log(1)", "public, max-age=31536000, immutable", false},
		{"missing asset is not cached forever", "/assets/gone.js", http.StatusNotFound, "", "", false},
		{"favicon", "/favicon.svg", http.StatusOK, "<svg/>", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(e, http.MethodGet, tc.path, "")
			assert.Equal(t, tc.wantCode, rec.Code)
			if tc.wantBody != "" {
				assert.Equal(t, tc.wantBody, rec.Body.String())
			}
			assert.Equal(t, tc.wantCache, rec.Header().Get("Cache-Control"))
		})
	}
}

func TestNewAppMountsTheAPIBehindAuth(t *testing.T) {
	t.Setenv("JWT_SECRET", "env-secret")
	database := migrated(t)
	e, _ := newApp(database, "photoframe.db", t.TempDir(), staticDir(t))

	rec := serve(e, http.MethodGet, "/api/status", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"status":"ok"`)

	assert.Equal(t, http.StatusUnauthorized, serve(e, http.MethodGet, "/api/settings", "").Code)
	assert.Equal(t, http.StatusUnauthorized, serve(e, http.MethodGet, "/image", "").Code)

	// A session signed with the env secret is accepted: newApp used it.
	auth := service.NewAuthService(database, "env-secret")
	require.NoError(t, auth.Register("admin", "pw"))
	tok, err := auth.Login("admin", "pw", "test", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, serve(e, http.MethodGet, "/api/settings", tok).Code)

	// CORS lets the dev server through.
	req := httptest.NewRequest(http.MethodOptions, "/api/settings", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.Equal(t, "http://localhost:5173", rec.Header().Get("Access-Control-Allow-Origin"))
}

func TestNewAppRemovesLeftoverServedThumbnails(t *testing.T) {
	t.Setenv("JWT_SECRET", "env-secret")
	dataDir := t.TempDir()
	stale := filepath.Join(dataDir, "thumb_123.jpg")
	keep := filepath.Join(dataDir, "photo.jpg")
	require.NoError(t, os.WriteFile(stale, []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(keep, []byte("x"), 0o644))

	newApp(migrated(t), "photoframe.db", dataDir, staticDir(t))
	_, err := os.Stat(stale)
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(keep)
	assert.NoError(t, err)
}

func TestCleanupTempThumbnailsToleratesErrors(t *testing.T) {
	// A pattern error or a missing directory is logged, not fatal.
	cleanupTempThumbnails("[")
	missing := filepath.Join(t.TempDir(), "missing")
	cleanupTempThumbnails(missing)
	_, err := os.Stat(missing)
	assert.True(t, os.IsNotExist(err), "nothing is created")

	// One thumbnail that cannot be removed (a non-empty directory) does not
	// stop the rest from being cleaned up.
	dataDir := t.TempDir()
	stuck := filepath.Join(dataDir, "thumb_1.jpg")
	require.NoError(t, os.MkdirAll(filepath.Join(stuck, "inner"), 0o755))
	var stale []string
	for _, n := range []string{"thumb_0.jpg", "thumb_2.jpg"} {
		p := filepath.Join(dataDir, n)
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))
		stale = append(stale, p)
	}
	cleanupTempThumbnails(dataDir)
	for _, p := range stale {
		_, err := os.Stat(p)
		assert.True(t, os.IsNotExist(err), "%s removed", p)
	}
	_, err = os.Stat(stuck)
	assert.NoError(t, err, "the one that failed is left alone")
}

func TestResolveJWTSecret(t *testing.T) {
	t.Run("environment wins", func(t *testing.T) {
		settings := service.NewSettingsService(migrated(t))
		require.NoError(t, settings.Set("jwt_secret", "stored"))
		t.Setenv("JWT_SECRET", "  from-env  ")
		assert.Equal(t, "from-env", resolveJWTSecret(settings))
	})
	t.Run("stored secret next", func(t *testing.T) {
		settings := service.NewSettingsService(migrated(t))
		require.NoError(t, settings.Set("jwt_secret", "stored"))
		t.Setenv("JWT_SECRET", "   ")
		assert.Equal(t, "stored", resolveJWTSecret(settings))
	})
	t.Run("generated and persisted", func(t *testing.T) {
		settings := service.NewSettingsService(migrated(t))
		t.Setenv("JWT_SECRET", "")
		first := resolveJWTSecret(settings)
		assert.Len(t, first, 64, "32 random bytes, hex encoded")
		stored, err := settings.Get("jwt_secret")
		require.NoError(t, err)
		assert.Equal(t, first, stored)
		assert.Equal(t, first, resolveJWTSecret(settings), "the next boot reuses it")
	})
	t.Run("generated even when it cannot be stored", func(t *testing.T) {
		database := migrated(t)
		settings := service.NewSettingsService(database)
		require.NoError(t, database.Exec("DROP TABLE settings").Error)
		t.Setenv("JWT_SECRET", "")
		assert.Len(t, resolveJWTSecret(settings), 64)
	})
}

func TestBackfillDeviceTokensMatchesByUniqueName(t *testing.T) {
	database := migrated(t)
	for _, name := range []string{"Kitchen", "Twin", "Twin"} {
		require.NoError(t, database.Create(&model.Device{Name: name}).Error)
	}
	var kitchen model.Device
	require.NoError(t, database.Where("name = ?", "Kitchen").First(&kitchen).Error)
	keys := []model.APIKey{
		{Name: "Kitchen", UserID: 1},
		{Name: "Twin", UserID: 1},
		{Name: "Nobody", UserID: 1},
		{Name: "Kitchen", UserID: 1, Scope: model.ScopePages},
	}
	for i := range keys {
		require.NoError(t, database.Create(&keys[i]).Error)
	}

	backfillDeviceTokens(database)
	backfillDeviceTokens(database) // idempotent

	var got []model.APIKey
	require.NoError(t, database.Order("id").Find(&got).Error)
	require.NotNil(t, got[0].DeviceID)
	assert.Equal(t, kitchen.ID, *got[0].DeviceID)
	assert.Nil(t, got[1].DeviceID, "ambiguous names are skipped")
	assert.Nil(t, got[2].DeviceID, "no matching device")
	assert.Nil(t, got[3].DeviceID, "not a frame's")
}

func TestNewAppRegistersEveryImageSource(t *testing.T) {
	t.Setenv("JWT_SECRET", "env-secret")
	database := migrated(t)
	e, _ := newApp(database, "photoframe.db", t.TempDir(), staticDir(t))
	auth := service.NewAuthService(database, "env-secret")
	require.NoError(t, auth.Register("admin", "pw"))
	var user model.User
	require.NoError(t, database.First(&user).Error)

	// Each source the dashboard offers resolves to a plugin: an unknown one
	// would answer "invalid source" (404) instead of trying to fetch.
	for _, src := range []string{
		model.SourceGallery, model.SourceImmich, model.SourceGooglePhotos, model.SourceSynologyPhotos,
		model.SourceUnsplash, model.SourcePexels, model.SourceURLProxy, model.SourceFractal, model.SourceDLA,
	} {
		d := model.Device{Name: src, Source: src, Width: 40, Height: 24}
		require.NoError(t, database.Create(&d).Error)
		tok, err := auth.GenerateDeviceToken(user.ID, user.Username, d.Name, &d.ID)
		require.NoError(t, err)
		rec := serve(e, http.MethodGet, "/image", tok)
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		assert.False(t, rec.Code == http.StatusNotFound && strings.Contains(body["error"], "invalid source"),
			"source %s is registered (got %d %s)", src, rec.Code, rec.Body.String())
	}
}

// A route renamed in the API would otherwise be refused by the demo unnoticed.
func TestTheDemoAllowsRoutesThatExist(t *testing.T) {
	t.Setenv("JWT_SECRET", "env-secret")
	e, _ := newApp(migrated(t), "photoframe.db", t.TempDir(), staticDir(t))
	routes := map[string]bool{}
	for _, r := range e.Routes() {
		routes[r.Method+" "+r.Path] = true
	}
	for _, r := range demo.Changes() {
		assert.True(t, routes[r], r)
	}
	assert.True(t, routes["GET /api/devices/:id/frame/*"])
	assert.True(t, routes["GET /api/auth/google/callback"])
}
