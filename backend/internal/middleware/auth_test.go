package middleware

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// A frame's device token reaches only the routes a frame uses; frames give it
// to anyone who can read their config, so it must never reach the admin API.
func TestDeviceTokenOnlyReachesDeviceRoutes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "auth.db")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.APIKey{}, &model.UserSession{}))
	auth := service.NewAuthService(db, "secret")
	require.NoError(t, auth.Register("admin", "pw"))
	var user model.User
	require.NoError(t, db.Where("username = ?", "admin").First(&user).Error)
	devID := uint(1)
	deviceTok, err := auth.GenerateDeviceToken(user.ID, "admin", "frame", &devID)
	require.NoError(t, err)
	sessionTok, err := auth.Login("admin", "pw", "ua", "ip")
	require.NoError(t, err)

	e := echo.New()
	ok := func(c echo.Context) error { return c.String(http.StatusOK, "ok") }
	e.GET("/image", ok, DeviceMiddleware(auth))
	e.POST("/api/device-config/sync", ok, DeviceMiddleware(auth))
	e.Group("/api", JWTMiddleware(auth)).GET("/settings", ok)

	status := func(method, path, token string) int {
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Code
	}

	assert.Equal(t, http.StatusOK, status(http.MethodGet, "/image", deviceTok))
	assert.Equal(t, http.StatusOK, status(http.MethodPost, "/api/device-config/sync", deviceTok))
	assert.Equal(t, http.StatusForbidden, status(http.MethodGet, "/api/settings", deviceTok))

	// The web UI's session still reaches both
	assert.Equal(t, http.StatusOK, status(http.MethodGet, "/image", sessionTok))
	assert.Equal(t, http.StatusOK, status(http.MethodGet, "/api/settings", sessionTok))

	assert.Equal(t, http.StatusUnauthorized, status(http.MethodGet, "/api/settings", ""))
	assert.Equal(t, http.StatusUnauthorized, status(http.MethodGet, "/image", "garbage"))
}
