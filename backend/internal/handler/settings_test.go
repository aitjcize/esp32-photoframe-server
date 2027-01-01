package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

func settingsHandler(t *testing.T, stored map[string]string) (*Handler, *service.SettingsService) {
	t.Helper()
	n := handlerFrameDBCounter.Add(1)
	db, err := gorm.Open(sqlite.Open(
		fmt.Sprintf("file:handler_settings_test_%d?mode=memory&cache=shared", n)), &gorm.Config{})
	require.NoError(t, err)
	serialiseTestDB(t, db)
	require.NoError(t, db.AutoMigrate(&model.Setting{}))
	s := service.NewSettingsService(db)
	for k, v := range stored {
		require.NoError(t, s.Set(k, v))
	}
	return NewHandler(s, service.NewTelegramService(db, t.TempDir(), s, nil)), s
}

func TestGetSettingsHidesSecrets(t *testing.T) {
	h, _ := settingsHandler(t, map[string]string{
		"jwt_secret":           "signing-key",
		"google_client_id":     "client-id",
		"google_client_secret": "client-secret",
		"openai_api_key":       "sk-openai",
		"telegram_bot_token":   "",
		"image_source":         "left over from an old version",
	})
	rec := httptest.NewRecorder()
	require.NoError(t, h.GetSettings(echo.New().NewContext(
		httptest.NewRequest(http.MethodGet, "/", nil), rec)))
	require.Equal(t, http.StatusOK, rec.Code)

	for _, secret := range []string{"signing-key", "client-secret", "sk-openai"} {
		assert.NotContains(t, rec.Body.String(), secret)
	}
	var got map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, map[string]any{
		"google_client_id":         "client-id",
		"has_google_client_secret": true,
		"has_home_assistant_token": false,
		"home_assistant_app":       false,
		"has_openai_api_key":       true,
		"has_google_api_key":       false,
		"has_telegram_bot_token":   false,
	}, got)
}

func postSettings(t *testing.T, h *Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	_ = h.UpdateSettings(echo.New().NewContext(req, rec))
	return rec
}

func TestUpdateSettingsKeepsBlankSecrets(t *testing.T) {
	h, s := settingsHandler(t, map[string]string{
		"openai_api_key": "sk-old",
		"google_api_key": "g-old",
	})
	rec := postSettings(t, h, `{"settings":{"openai_api_key":"","google_api_key":"g-new","show_date":"false"}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	v, _ := s.Get("openai_api_key")
	assert.Equal(t, "sk-old", v, "a blank secret leaves the stored one")
	v, _ = s.Get("google_api_key")
	assert.Equal(t, "g-new", v)
	v, _ = s.Get("show_date")
	assert.Equal(t, "false", v)
}

func TestUpdateSettingsClearsSecret(t *testing.T) {
	h, s := settingsHandler(t, map[string]string{"telegram_bot_token": "123:abc"})
	rec := postSettings(t, h, `{"settings":{"telegram_push_enabled":"false"},"clear":["telegram_bot_token"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	v, _ := s.Get("telegram_bot_token")
	assert.Equal(t, "", v)
}

func TestUpdateSettingsRefusesUnknownKeys(t *testing.T) {
	for name, body := range map[string]string{
		"jwt_secret":       `{"settings":{"show_date":"false","jwt_secret":"attacker-known"}}`,
		"arbitrary key":    `{"settings":{"something_else":"x"}}`,
		"clear jwt_secret": `{"clear":["jwt_secret"]}`,
		"clear plain key":  `{"clear":["show_date"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h, s := settingsHandler(t, map[string]string{"jwt_secret": "signing-key", "show_date": "true"})
			rec := postSettings(t, h, body)
			assert.Equal(t, http.StatusBadRequest, rec.Code)

			v, _ := s.Get("jwt_secret")
			assert.Equal(t, "signing-key", v)
			v, _ = s.Get("show_date")
			assert.Equal(t, "true", v, "nothing is written when any key is refused")
		})
	}
}

// The Telegram push targets are device ids; anything else would reach the
// database as SQL when the bot looks them up.
func TestTelegramTargetsMustBeDeviceIDs(t *testing.T) {
	h, s := settingsHandler(t, nil)
	rec := postSettings(t, h, `{"settings":{"telegram_target_device_id":"1 AND 1=1"}}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec = postSettings(t, h, `{"settings":{"telegram_target_device_id":"1, 3"}}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	v, _ := s.Get("telegram_target_device_id")
	assert.Equal(t, "1, 3", v)
}

func postJSON(t *testing.T, handle echo.HandlerFunc, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	_ = handle(echo.New().NewContext(req, rec)) // a refusal is in the response too
	return rec
}

func TestHomeAssistantTokenStaysWithItsAddress(t *testing.T) {
	t.Setenv("SUPERVISOR_TOKEN", "")
	h, s := settingsHandler(t, nil)
	assert.Nil(t, s.HomeAssistant())

	postJSON(t, h.UpdateSettings, `{"settings":{"home_assistant_url":"http://ha:8123","home_assistant_token":"one"}}`)
	assert.Equal(t, &btwake.HomeAssistant{URL: "http://ha:8123", Token: "one"}, s.HomeAssistant())
	postJSON(t, h.UpdateSettings, `{"settings":{"home_assistant_url":"http://ha:8123","home_assistant_token":""}}`)
	assert.Equal(t, "one", s.HomeAssistant().Token, "unchanged")
	postJSON(t, h.UpdateSettings, `{"settings":{"home_assistant_url":"http://other:8123"}}`)
	assert.Nil(t, s.HomeAssistant(), "the token was for the old address")
	postJSON(t, h.UpdateSettings, `{"settings":{"home_assistant_url":"http://ha:8123","home_assistant_token":"two"}}`)
	assert.Equal(t, "two", s.HomeAssistant().Token)
}

func TestHomeAssistantAsItsApp(t *testing.T) {
	t.Setenv("SUPERVISOR_TOKEN", "given")
	h, s := settingsHandler(t, map[string]string{"home_assistant_url": "http://old", "home_assistant_token": "old"})
	assert.Equal(t, &btwake.HomeAssistant{URL: "http://supervisor/core", Token: "given"}, s.HomeAssistant())
	rec := httptest.NewRecorder()
	require.NoError(t, h.GetSettings(echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)))
	assert.Contains(t, rec.Body.String(), `"home_assistant_app":true`)
	assert.NotContains(t, rec.Body.String(), "given")
}

func TestCheckHomeAssistant(t *testing.T) {
	t.Setenv("SUPERVISOR_TOKEN", "")
	h, s := settingsHandler(t, nil)
	assert.Equal(t, http.StatusBadRequest, postJSON(t, h.CheckHomeAssistant, "").Code)

	code, services := http.StatusOK, `[{"domain":"esp32_photoframe","services":{"wake":{}}}]`
	ha := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		fmt.Fprint(w, services)
	}))
	defer ha.Close()
	require.NoError(t, s.Set("home_assistant_url", ha.URL))
	require.NoError(t, s.Set("home_assistant_token", "tok"))
	assert.Equal(t, http.StatusOK, postJSON(t, h.CheckHomeAssistant, "").Code)

	services = "[]"
	said := postJSON(t, h.CheckHomeAssistant, "").Body.String()
	assert.Contains(t, said, "install or update")
	assert.Contains(t, said, `"connected":true`, "pages need no integration")
	code = http.StatusUnauthorized
	said = postJSON(t, h.CheckHomeAssistant, "").Body.String()
	assert.Contains(t, said, "refused the access token")
	assert.NotContains(t, said, `"connected":true`)
	ha.Close()
	rec := postJSON(t, h.CheckHomeAssistant, "")
	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Contains(t, rec.Body.String(), "did not answer")
	assert.NotContains(t, rec.Body.String(), "127.0.0.1")
}
