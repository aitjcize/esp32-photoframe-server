package handler

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

func TestHealthCheckIsPublicAndReportsVersion(t *testing.T) {
	a := newTestApp(t)
	rec := a.request(http.MethodGet, "/api/status", nil, "")
	require.Equal(t, http.StatusOK, rec.Code)
	got := decodeJSON[map[string]string](t, rec)
	assert.Equal(t, "ok", got["status"])
	assert.Contains(t, got, "version")
}

func TestAuthStatusAndRegisterOnlyOnce(t *testing.T) {
	a := newTestApp(t)

	rec := a.request(http.MethodGet, "/api/auth/status", nil, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, map[string]bool{"initialized": true}, decodeJSON[map[string]bool](t, rec))

	rec = a.request(http.MethodPost, "/api/auth/register", map[string]string{"username": "eve", "password": "x"}, "")
	assert.Equal(t, http.StatusForbidden, rec.Code, "a second account cannot be registered")
	assert.Contains(t, rec.Body.String(), "setup already completed")
}

func TestRegisterValidatesFields(t *testing.T) {
	a := newTestApp(t)
	// Start from an empty user table so registration is open.
	require.NoError(t, a.db.Exec("DELETE FROM users").Error)

	rec := a.request(http.MethodGet, "/api/auth/status", nil, "")
	assert.Equal(t, map[string]bool{"initialized": false}, decodeJSON[map[string]bool](t, rec))

	for _, body := range []any{
		map[string]string{"username": "", "password": "pw"},
		map[string]string{"username": "admin", "password": ""},
	} {
		rec := a.request(http.MethodPost, "/api/auth/register", body, "")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), "username and password required")
	}
	rec = a.request(http.MethodPost, "/api/auth/register", "{not json", "")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestLogin(t *testing.T) {
	a := newTestApp(t)
	cases := []struct {
		name     string
		body     any
		wantCode int
	}{
		{"right password", map[string]string{"username": "admin", "password": "pw"}, http.StatusOK},
		{"wrong password", map[string]string{"username": "admin", "password": "nope"}, http.StatusUnauthorized},
		{"unknown user", map[string]string{"username": "bob", "password": "pw"}, http.StatusUnauthorized},
		{"malformed body", "{", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := a.request(http.MethodPost, "/api/auth/login", tc.body, "")
			assert.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
			if tc.wantCode == http.StatusOK {
				tok := decodeJSON[map[string]string](t, rec)["token"]
				assert.Equal(t, http.StatusOK, a.request(http.MethodGet, "/api/settings", nil, tok).Code)
			}
		})
	}
}

func TestRefreshExtendsTheSameSession(t *testing.T) {
	a := newTestApp(t)
	_, deviceTok := a.device(model.Device{})
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, "/api/auth/refresh", nil, "").Code)
	assert.Equal(t, http.StatusForbidden, a.request(http.MethodPost, "/api/auth/refresh", nil, deviceTok).Code)

	// A day left of it
	soon := time.Now().Add(24 * time.Hour)
	require.NoError(t, a.db.Model(&model.UserSession{}).Where("1 = 1").Update("expires_at", soon).Error)
	var before int64
	require.NoError(t, a.db.Model(&model.UserSession{}).Count(&before).Error)

	rec := a.admin(http.MethodPost, "/api/auth/refresh", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	fresh := decodeJSON[map[string]string](t, rec)["token"]
	claims, err := a.auth.ValidateToken(fresh)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(30*24*time.Hour), claims.ExpiresAt.Time, time.Minute)

	var session model.UserSession
	require.NoError(t, a.db.First(&session, claims.KeyID).Error)
	assert.WithinDuration(t, claims.ExpiresAt.Time, session.ExpiresAt, time.Minute)
	var after int64
	require.NoError(t, a.db.Model(&model.UserSession{}).Count(&after).Error)
	assert.Equal(t, before, after, "no second session")
	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, "/api/settings", nil).Code, "the reply may be lost")

	// Signing it out ends both tokens, and neither can bring it back
	require.NoError(t, a.auth.RevokeSession(claims.UserID, claims.KeyID))
	for _, tok := range []string{a.token, fresh} {
		assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, "/api/auth/refresh", nil, tok).Code)
	}
	_, err = a.auth.RefreshSession(fresh)
	assert.ErrorIs(t, err, service.ErrSessionRevoked, "revoked after the token was checked")
}

func TestProtectedRoutesRequireASession(t *testing.T) {
	a := newTestApp(t)
	_, deviceTok := a.device(model.Device{Source: model.SourceFractal})

	cases := []struct {
		name     string
		token    string
		path     string
		wantCode int
	}{
		{"no token", "", "/api/settings", http.StatusUnauthorized},
		{"garbage token", "garbage", "/api/devices", http.StatusUnauthorized},
		{"device token on admin API", deviceTok, "/api/settings", http.StatusForbidden},
		{"device token on token list", deviceTok, "/api/auth/tokens", http.StatusForbidden},
		{"session", a.token, "/api/settings", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantCode, a.request(http.MethodGet, tc.path, nil, tc.token).Code)
		})
	}

	// The token may also come as ?token= (frames that cannot set headers).
	rec := a.request(http.MethodGet, "/api/settings?token="+a.token, nil, "")
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestDeviceTokenLifecycle(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall"})
	other, _ := a.device(model.Device{Name: "Den"})

	rec := a.admin(http.MethodPost, "/api/auth/tokens", map[string]any{"device_id": d.ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	tok := decodeJSON[map[string]string](t, rec)["token"]
	require.NotEmpty(t, tok)

	// The token reaches its own frame's routes but not the admin API.
	assert.Equal(t, http.StatusForbidden, a.request(http.MethodGet, "/api/devices", nil, tok).Code)
	sync := func(stamp int) {
		t.Helper()
		rec := a.request(http.MethodPost, "/api/device-config/sync", map[string]any{"config_last_updated": stamp}, tok)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}
	sync(11)
	assert.EqualValues(t, 11, a.reload(d).ConfigLastUpdated, "the token acts as the frame it is bound to")
	assert.Zero(t, a.reload(other).ConfigLastUpdated)

	rec = a.admin(http.MethodGet, "/api/auth/tokens", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	keys := decodeJSON[[]model.APIKey](t, rec)
	var created *model.APIKey
	for i := range keys {
		if keys[i].DeviceID != nil && *keys[i].DeviceID == d.ID && keys[i].Name == "Device Token" {
			created = &keys[i]
		}
	}
	require.NotNil(t, created, "the new token is listed under the default name")

	// Rebind the token to another device.
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/auth/tokens/%d", created.ID), map[string]any{"device_id": other.ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var stored model.APIKey
	require.NoError(t, a.db.First(&stored, created.ID).Error)
	require.NotNil(t, stored.DeviceID)
	assert.Equal(t, other.ID, *stored.DeviceID)
	// The same token now acts as the other frame.
	sync(22)
	assert.EqualValues(t, 22, a.reload(other).ConfigLastUpdated)
	assert.EqualValues(t, 11, a.reload(d).ConfigLastUpdated)

	// Revoked tokens stop working.
	rec = a.admin(http.MethodDelete, fmt.Sprintf("/api/auth/tokens/%d", created.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, "/api/device-config/sync", map[string]any{}, tok).Code)
}

func TestSessionsCanBeListedAndRevoked(t *testing.T) {
	a := newTestApp(t)
	rec := a.request(http.MethodPost, "/api/auth/login", map[string]string{"username": "admin", "password": "pw"}, "", "User-Agent", "second-browser")
	require.Equal(t, http.StatusOK, rec.Code)
	second := decodeJSON[map[string]string](t, rec)["token"]

	rec = a.admin(http.MethodGet, "/api/auth/sessions", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	sessions := decodeJSON[[]model.UserSession](t, rec)
	var target *model.UserSession
	for i := range sessions {
		if sessions[i].UserAgent == "second-browser" {
			target = &sessions[i]
		}
	}
	require.NotNil(t, target, "the second login is listed with its user agent")

	rec = a.admin(http.MethodDelete, fmt.Sprintf("/api/auth/sessions/%d", target.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, "/api/settings", nil, second).Code)
	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, "/api/settings", nil).Code, "other sessions survive")
}

func TestUpdateAccount(t *testing.T) {
	a := newTestApp(t)

	rec := a.admin(http.MethodPost, "/api/auth/account", map[string]string{"new_password": "x"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "current password is required")

	rec = a.admin(http.MethodPost, "/api/auth/account", map[string]string{"old_password": "wrong", "new_password": "x"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = a.admin(http.MethodPost, "/api/auth/account", map[string]string{"old_password": "pw", "new_username": "root", "new_password": "s3cret"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	login := func(user, pass string) int {
		return a.request(http.MethodPost, "/api/auth/login", map[string]string{"username": user, "password": pass}, "").Code
	}
	assert.Equal(t, http.StatusUnauthorized, login("admin", "pw"))
	assert.Equal(t, http.StatusOK, login("root", "s3cret"))
}

func TestNewPasswordSignsOutOtherLogins(t *testing.T) {
	a := newTestApp(t)
	_, deviceTok := a.device(model.Device{Source: model.SourceFractal})
	other, err := a.auth.Login("admin", "pw", "lost phone", "10.0.0.9")
	require.NoError(t, err)
	change := func(body map[string]string) {
		t.Helper()
		rec := a.admin(http.MethodPost, "/api/auth/account", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	change(map[string]string{"old_password": "pw", "new_username": "root"})
	assert.Equal(t, http.StatusOK, a.request(http.MethodGet, "/api/settings", nil, other).Code, "only the name changed")

	change(map[string]string{"old_password": "pw", "new_password": "s3cret"})
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, "/api/settings", nil, other).Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, "/api/auth/refresh", nil, other).Code)
	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, "/api/settings", nil).Code, "the login that changed it")
	_, err = a.auth.ValidateToken(deviceTok)
	assert.NoError(t, err, "frames keep their tokens")
}

func TestRotateSecretInvalidatesEveryToken(t *testing.T) {
	a := newTestApp(t)
	_, deviceTok := a.device(model.Device{Source: model.SourceFractal})

	rec := a.admin(http.MethodPost, "/api/auth/rotate-secret", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	stored, err := a.settings.Get("jwt_secret")
	require.NoError(t, err)
	assert.NotEmpty(t, stored, "the new secret is persisted")
	assert.NotEqual(t, "test-jwt-secret", stored)

	assert.Equal(t, http.StatusUnauthorized, a.admin(http.MethodGet, "/api/settings", nil).Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, "/image", nil, deviceTok).Code)

	rec = a.request(http.MethodPost, "/api/auth/login", map[string]string{"username": "admin", "password": "pw"}, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, http.StatusOK, a.request(http.MethodGet, "/api/settings", nil, decodeJSON[map[string]string](t, rec)["token"]).Code)
}
