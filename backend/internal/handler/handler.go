package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/version"
	"github.com/labstack/echo/v4"
)

type Handler struct {
	settings *service.SettingsService
	telegram *service.TelegramService
}

func NewHandler(s *service.SettingsService, t *service.TelegramService) *Handler {
	return &Handler{settings: s, telegram: t}
}

// HealthCheck reports liveness plus the build-time server version (issue #6:
// lets users on the "latest" image tag see which version they're running).
func (h *Handler) HealthCheck(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]string{
		"status":  "ok",
		"version": version.Version,
	})
}

// Settings the web UI reads and writes through /api/settings.
var plainSettings = map[string]bool{
	"orientation":               true,
	"display_width":             true,
	"display_height":            true,
	"collage_mode":              true,
	"show_date":                 true,
	"show_weather":              true,
	"weather_lat":               true,
	"weather_lon":               true,
	"device_image_base_url":     true,
	"google_client_id":          true,
	"telegram_album_id":         true,
	"telegram_push_enabled":     true,
	"telegram_target_device_id": true,
	"telegram_allowed_chat_ids": true,
}

// Secrets are write-only: the server uses them, the browser never needs
// them. GET reports only has_<key>; a POST with an empty value keeps the
// stored one, and Clear removes it. jwt_secret is in neither list -- it
// changes only through POST /api/auth/rotate-secret.
var secretSettings = map[string]bool{
	"google_client_secret": true,
	"telegram_bot_token":   true,
	"openai_api_key":       true,
	"google_api_key":       true,
}

func (h *Handler) GetSettings(c echo.Context) error {
	all, err := h.settings.GetAll()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	out := make(map[string]any, len(plainSettings)+len(secretSettings))
	for k, v := range all {
		if plainSettings[k] {
			out[k] = v
		}
	}
	for k := range secretSettings {
		out["has_"+k] = all[k] != ""
	}
	return c.JSON(http.StatusOK, out)
}

// isIDList reports whether v is a comma-separated list of numeric ids (or empty).
func isIDList(v string) bool {
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, err := strconv.ParseUint(part, 10, 64); err != nil {
			return false
		}
	}
	return true
}

type UpdateSettingsRequest struct {
	Settings map[string]string `json:"settings"`
	// Secrets to remove. An empty value in Settings means "unchanged".
	Clear []string `json:"clear"`
}

func (h *Handler) UpdateSettings(c echo.Context) error {
	var req UpdateSettingsRequest
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "Invalid request")
	}

	// Check every key before writing any.
	for k := range req.Settings {
		if !plainSettings[k] && !secretSettings[k] {
			return respondError(c, http.StatusBadRequest, "Unknown setting: "+k)
		}
	}
	for _, k := range req.Clear {
		if !secretSettings[k] {
			return respondError(c, http.StatusBadRequest, "Not a clearable setting: "+k)
		}
	}
	if v, ok := req.Settings["telegram_target_device_id"]; ok && !isIDList(v) {
		return respondError(c, http.StatusBadRequest, "telegram_target_device_id must be device ids")
	}

	writes := make(map[string]string, len(req.Settings)+len(req.Clear))
	for k, v := range req.Settings {
		if secretSettings[k] && v == "" {
			continue
		}
		writes[k] = v
	}
	for _, k := range req.Clear {
		writes[k] = ""
	}

	for k, v := range writes {
		if err := h.settings.Set(k, v); err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}

		// Dynamic Telegram Restart
		if k == "telegram_bot_token" {
			go h.telegram.Restart(v)
		}
	}

	return c.JSON(http.StatusOK, map[string]string{"status": "updated"})
}
