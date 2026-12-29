package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

// frameTokens tells the access tokens the frame may use here, also those bound
// to it later.
func (h *ImageHandler) frameTokens(c echo.Context, deviceID uint) func(token string) bool {
	userID, _ := c.Get("user_id").(uint)
	return func(token string) bool {
		claims, err := h.auth.ValidateToken(token)
		return err == nil && claims.IsDevice() && claims.UserID == userID && claims.DeviceID == deviceID
	}
}

// updateStatusURL fits the status_url of an edit to its schedules, and
// reports whether it changed the edit.
func (h *ImageHandler) updateStatusURL(c echo.Context, device model.Device, cfg map[string]interface{}) bool {
	current, ok := cfg[service.StatusURLKey].(string)
	if !ok {
		if current, ok = service.StatusURLOf(device.DeviceConfig); !ok {
			return false // Firmware without it, as far as known
		}
	}
	after, err := json.Marshal(cfg)
	if err != nil || !service.HasSchedules(string(after)) {
		return false
	}
	// Cleared by this edit, it stays so
	was, _ := service.StatusURLOf(device.DeviceConfig)
	cleared := current == "" && was != ""
	next, filled := service.NextStatusURL(device.DeviceConfig, string(after), current,
		device.StatusURLFilled || cleared, h.frameTokens(c, device.ID))
	if filled != device.StatusURLFilled {
		h.db.Model(&model.Device{}).Where("id = ?", device.ID).Update("status_url_filled", filled)
	}
	if sent, ok := cfg[service.StatusURLKey]; ok && sent == next {
		return false
	}
	cfg[service.StatusURLKey] = next
	return true
}

// lacksStatusURL reports whether the stored config is from before the frame got
// firmware with the status_url setting.
func lacksStatusURL(c echo.Context, device *model.Device) bool {
	_, known := service.StatusURLOf(device.DeviceConfig)
	return !known && photoframe.HasStatusURL(c.Request().Header.Get("X-Firmware-Version"))
}

// offerStatusURL stores this server's status URL as an edit for a frame that
// was read to have the setting, to go out with this image. frameTS is the
// frame's config version.
func (h *ImageHandler) offerStatusURL(c echo.Context, device *model.Device, frameTS int64) {
	current, ok := service.StatusURLOf(device.DeviceConfig)
	if !ok || device.StatusURLFilled || device.ScheduleEditPending || frameTS > device.ConfigLastUpdated {
		return
	}
	next, filled := service.NextStatusURL(device.DeviceConfig, device.DeviceConfig, current, false,
		h.frameTokens(c, device.ID))
	var cfg map[string]json.RawMessage
	if !filled || json.Unmarshal([]byte(device.DeviceConfig), &cfg) != nil {
		return
	}
	updates := map[string]interface{}{"status_url_filled": true}
	if next != current {
		cfg[service.StatusURLKey], _ = json.Marshal(next)
		raw, err := json.Marshal(cfg)
		if err != nil {
			return
		}
		updates["device_config"] = string(raw)
		updates["config_last_updated"] = max(time.Now().Unix(), device.ConfigLastUpdated+1)
		updates["config_undelivered"] = true
	}
	// Not over a save made meanwhile
	res := h.db.Model(&model.Device{}).
		Where("id = ? AND config_last_updated = ? AND device_config = ?",
			device.ID, device.ConfigLastUpdated, device.DeviceConfig).
		Updates(updates)
	if res.Error != nil || res.RowsAffected == 0 {
		return
	}
	device.StatusURLFilled = true
	if raw, ok := updates["device_config"].(string); ok {
		device.DeviceConfig = raw
		device.ConfigLastUpdated = updates["config_last_updated"].(int64)
		device.ConfigUndelivered = true
	}
}

// heardFrom adds what a request from the frame tells about it to updates:
// that it is up, its battery level (-1 if unknown) and firmware version.
func heardFrom(updates map[string]interface{}, battery int, firmware string) {
	now := time.Now()
	updates["seen_at"] = now
	if battery >= 0 && battery <= 100 {
		updates["battery_level"] = battery
		updates["battery_reported_at"] = now
	}
	if firmware != "" && len(firmware) <= 32 {
		updates["firmware_version"] = firmware
	}
}

// ReportStatus records that a frame is up or goes to sleep. The frame is the
// one of its access token, or without one that of its device_id.
// POST /api/frame-status
func (h *ImageHandler) ReportStatus(c echo.Context) error {
	var req struct {
		DeviceID        string `json:"device_id"`
		State           string `json:"state"`
		FirmwareVersion string `json:"firmware_version"`
		BatteryLevel    *int   `json:"battery_level"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if req.State != model.FrameOnline && req.State != model.FrameOffline {
		return respondError(c, http.StatusBadRequest, "state must be online or offline")
	}
	frame := h.db.Model(&model.Device{})
	if device, ok := h.identifyDevice(c); ok {
		frame = frame.Where("id = ?", device.ID)
		// To know it by once its schedules no longer send the token
		service.RememberFrameID(h.db, device.ID, device.Host, &photoframe.SystemInfo{DeviceID: req.DeviceID})
	} else if req.DeviceID != "" {
		frame = frame.Where("ota_device_id = ?", req.DeviceID)
	} else {
		return respondError(c, http.StatusBadRequest, "device_id is required without an access token")
	}
	battery := -1
	if req.BatteryLevel != nil {
		battery = *req.BatteryLevel
	}
	updates := map[string]interface{}{"reported_state": req.State}
	heardFrom(updates, battery, req.FirmwareVersion)
	res := frame.Updates(updates)
	if res.Error != nil {
		return respondError(c, http.StatusInternalServerError, "failed to store the status")
	}
	if res.RowsAffected == 0 {
		return respondError(c, http.StatusNotFound, "this server does not have the frame")
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}
