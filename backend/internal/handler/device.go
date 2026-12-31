package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"io/ioutil"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

type DeviceHandler struct {
	deviceService *service.DeviceService
	conns         *service.ConnectionManager
	db            *gorm.DB
}

func NewDeviceHandler(deviceService *service.DeviceService, conns *service.ConnectionManager, db *gorm.DB) *DeviceHandler {
	return &DeviceHandler{
		deviceService: deviceService,
		conns:         conns,
		db:            db,
	}
}

// ... existing methods ... (List, Add, Update, Delete, Push)

// /api/devices/:id/ota/channel is session-only, like changing a frame password.
func (h *DeviceHandler) OTAChannel(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return respondError(c, http.StatusBadRequest, "invalid device")
	}
	req := service.OTARequest{Host: c.QueryParam("host")}
	if c.Request().Method != http.MethodGet {
		if c.Bind(&req) != nil || !photoframe.ValidChannel(req.Channel) {
			return respondError(c, http.StatusBadRequest, "expected stable or dev")
		}
		req.Cancel = c.Request().Method == http.MethodDelete
	}
	result, err := service.FrameOTAChannel(h.db, uint(id), req)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return respondError(c, http.StatusNotFound, "device not found")
	case errors.Is(err, service.ErrFrameChanged):
		return respondError(c, http.StatusConflict, err.Error())
	case err != nil:
		return respondError(c, http.StatusInternalServerError, "could not access release channel")
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, result)
}

// GET /api/devices
func (h *DeviceHandler) ListDevices(c echo.Context) error {
	devices, err := h.deviceService.ListDevices()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	// Older servers may have stored module settings inline in device_config.
	for i := range devices {
		devices[i].DeviceConfig = service.StripWakeConfig(devices[i].DeviceConfig)
	}
	return c.JSON(http.StatusOK, devices)
}

// POST /api/devices
func (h *DeviceHandler) AddDevice(c echo.Context) error {
	var req struct {
		Host          string  `json:"host"`
		EnableCollage bool    `json:"enable_collage"`
		ShowDate      bool    `json:"show_date"`
		ShowPhotoDate bool    `json:"show_photo_date"`
		ShowWeather   bool    `json:"show_weather"`
		WeatherLat    float64 `json:"weather_lat"`
		WeatherLon    float64 `json:"weather_lon"`
		Layout        string  `json:"layout"`
		DisplayMode   string  `json:"display_mode"`
		ShowCalendar  bool    `json:"show_calendar"`
		CalendarID    string  `json:"calendar_id"`
		// The Google Calendar connection CalendarID belongs to (nil: the
		// first connected account).
		CalendarConnectionID *uint  `json:"calendar_connection_id"`
		DateFormat           string `json:"date_format"`
		// Calendar events the layout shows (0: the layout's default).
		MaxCalendarEvents int `json:"max_calendar_events"`
		// Only needed when the frame requires a password on its own HTTP API.
		HTTPPassword string `json:"http_password"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	if req.Host == "" {
		return respondError(c, http.StatusBadRequest, "host required")
	}

	if len(req.HTTPPassword) > photoframe.MaxHTTPPasswordLen {
		return respondError(c, http.StatusBadRequest, fmt.Sprintf("frame password must be at most %d bytes", photoframe.MaxHTTPPasswordLen))
	}

	if err := validateMaxCalendarEvents(req.MaxCalendarEvents); err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}

	if req.Layout == "" {
		req.Layout = model.LayoutPhotoOverlay
	}

	device, err := h.deviceService.AddDevice(req.Host, req.HTTPPassword, req.EnableCollage, req.ShowDate, req.ShowPhotoDate, req.ShowWeather, req.WeatherLat, req.WeatherLon, req.Layout, req.DisplayMode, req.ShowCalendar, req.CalendarID, req.DateFormat)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	if req.CalendarConnectionID != nil {
		if err := h.db.Model(device).Update("calendar_connection_id", req.CalendarConnectionID).Error; err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		device.CalendarConnectionID = req.CalendarConnectionID
	}
	if req.MaxCalendarEvents != 0 {
		if err := h.db.Model(device).Update("max_calendar_events", req.MaxCalendarEvents).Error; err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		device.MaxCalendarEvents = req.MaxCalendarEvents
	}
	return c.JSON(http.StatusCreated, device)
}

// frameAuthRequiredCode marks a 409 that stands for the frame's 401 -- the
// frame refused the password this server has for it -- so the webapp can
// tell it from other conflicts and ask for the frame's password. It is a 409
// rather than the frame's 401 because the webapp reads a 401 as its own
// session expiring and logs the user out.
const frameAuthRequiredCode = "frame_auth_required"

// respondFrameAuthRequired answers that the frame refused the stored
// password, as {"error": msg, "code": "frame_auth_required"} with a 409.
func respondFrameAuthRequired(c echo.Context, msg string) error {
	if err := c.JSON(http.StatusConflict, map[string]string{"error": msg, "code": frameAuthRequiredCode}); err != nil {
		return err
	}
	return errors.New(msg)
}

// respondFrameAuthError answers for an err that is the frame refusing the
// stored password (401 -> 409 with frameAuthRequiredCode) or refusing to
// check it for now (429, with its Retry-After), and reports whether it did.
// Any other error is left to the caller. what names the action, for the
// message ("push the image").
func respondFrameAuthError(c echo.Context, err error, what string) (bool, error) {
	var se *photoframe.StatusError
	if !errors.As(err, &se) {
		return false, nil
	}
	switch se.StatusCode {
	case http.StatusUnauthorized:
		return true, respondFrameAuthRequired(c,
			"The frame refused the password this server has for it, so it could not "+what+". "+
				"Enter the frame's current password for this device and try again.")
	case http.StatusTooManyRequests:
		msg := "The frame is refusing password attempts from this server after too many wrong ones, so it could not " + what + "."
		if se.RetryAfter != "" {
			c.Response().Header().Set("Retry-After", se.RetryAfter)
			msg += " Try again in " + se.RetryAfter + " seconds."
		} else {
			msg += " Try again later."
		}
		return true, respondError(c, http.StatusTooManyRequests, msg)
	}
	return false, nil
}

// SetHTTPPassword stores the password for a frame whose own HTTP API is
// password-protected (esp32-photoframe #130), after checking it against the
// frame. Write-only on purpose: the value is never returned, only the
// http_password_set flag on the device. Send an empty string to forget it,
// which is what you do after turning the frame's authentication back off.
//
// A password the frame rejects is answered 409 (frameAuthRequiredCode) and
// not stored. One the frame cannot confirm -- it is asleep, locked out, or
// not asking for a password right now -- is stored anyway, with verified
// false and a warning saying why, since the user may be entering it ahead
// of the frame's next wake.
//
// PUT /api/devices/:id/http-password
func (h *DeviceHandler) SetHTTPPassword(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	var req struct {
		HTTPPassword string `json:"http_password"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if err := photoframe.ValidateHTTPPassword(req.HTTPPassword); err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}
	unverified, err := h.deviceService.SetHTTPPassword(uint(id), req.HTTPPassword)
	if err != nil {
		var fpe *service.FramePasswordError
		switch {
		case errors.Is(err, service.ErrDeviceNotFound):
			return respondError(c, http.StatusNotFound, "device not found")
		case errors.As(err, &fpe) && fpe.Kind == service.FrameWrongPassword:
			return respondFrameAuthRequired(c,
				"The frame rejected this password, so it was not stored. "+
					"Check the password on the frame's own web page and try again.")
		}
		return respondError(c, http.StatusInternalServerError, err.Error())
	}

	var device model.Device
	if err := h.db.Select("id", "auth_required", "auth_failed_at").First(&device, id).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	resp := map[string]interface{}{
		"http_password_set": req.HTTPPassword != "",
		"verified":          unverified == nil,
		"auth_required":     device.AuthRequired,
		"auth_failed_at":    device.AuthFailedAt,
	}
	if unverified != nil {
		resp["warning"] = httpPasswordUnverifiedMessage(unverified, req.HTTPPassword != "")
	}
	return c.JSON(http.StatusOK, resp)
}

// httpPasswordUnverifiedMessage says why the frame could not confirm a
// password that was stored anyway, and what happens next.
func httpPasswordUnverifiedMessage(e *service.FramePasswordError, set bool) string {
	stored := "The password was stored and will be used on the frame's next wake."
	if !set {
		stored = "The stored password was forgotten."
	}
	switch e.Kind {
	case service.FrameNoHost:
		return "This device has no host, so the frame could not be asked. " + stored
	case service.FrameWrongPassword:
		// Only for a forgotten password: a rejected one is not stored.
		return "The frame still requires a password, and this server now has none for it. " + stored
	case service.FrameLockedOut:
		msg := "The frame is refusing password checks from this server after too many wrong ones"
		if e.RetryAfter != "" {
			msg += " (for another " + e.RetryAfter + " seconds)"
		}
		return msg + ", so this one could not be checked. " + stored
	case service.FrameOpen:
		return "The frame does not require a password at the moment, so it could not confirm this one. " + stored
	case service.FrameUnsupported:
		return "The frame's firmware does not support a password, so it could not confirm this one. " + stored
	case service.FrameRefused:
		return "The frame answered, but did not confirm the password: " + e.Err.Error() + ". " + stored
	default:
		return "The frame could not be reached, so the password could not be checked. " + stored
	}
}

// ChangeFramePassword changes the password on the frame itself -- unlike
// SetHTTPPassword, which only records one the frame already has -- and then
// stores it so the server keeps talking to the frame. An empty password turns
// the frame's password off. If the frame does not take it, the stored
// password is left as it was.
//
// Frame-side failures never answer 401: the webapp reads a 401 as its own
// session expiring and logs the user out.
//
// POST /api/devices/:id/frame-password
func (h *DeviceHandler) ChangeFramePassword(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	var req struct {
		Password *string `json:"password"`
		// The host the user saw when asking; optional.
		Host string `json:"host"`
	}
	if err := c.Bind(&req); err != nil || req.Password == nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if err := photoframe.ValidateHTTPPassword(*req.Password); err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}

	verified, err := h.deviceService.ChangeFramePassword(uint(id), *req.Password, req.Host)
	if err != nil {
		return respondFramePasswordError(c, err)
	}

	// The store cleared the refusal flag along with the old password (see
	// service.ChangeFramePassword); reported as SetHTTPPassword reports it,
	// so the webapp can drop its badge without reloading the list.
	var device model.Device
	if err := h.db.Select("id", "auth_required", "auth_failed_at").First(&device, id).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	resp := map[string]interface{}{
		"http_password_set": *req.Password != "",
		"verified":          verified,
		"auth_required":     device.AuthRequired,
		"auth_failed_at":    device.AuthFailedAt,
	}
	if !verified {
		resp["warning"] = "The frame accepted the change, but reading its settings back with the new password did not confirm it. " +
			"The server now uses the new password; check the frame from its own web page."
	}
	return c.JSON(http.StatusOK, resp)
}

// respondFramePasswordError answers for a failed ChangeFramePassword.
func respondFramePasswordError(c echo.Context, err error) error {
	var fpe *service.FramePasswordError
	var fse *service.FramePasswordStoreError
	switch {
	case errors.Is(err, service.ErrDeviceNotFound):
		return respondError(c, http.StatusNotFound, "device not found")
	case errors.Is(err, service.ErrFrameHostChanged):
		return respondError(c, http.StatusConflict,
			"This device's host was changed elsewhere since the dialog was opened. Nothing was changed; reopen the device and try again.")
	case errors.As(err, &fpe):
		status, msg := framePasswordErrorResponse(fpe)
		if fpe.Kind == service.FrameLockedOut && fpe.RetryAfter != "" {
			c.Response().Header().Set("Retry-After", fpe.RetryAfter)
		}
		return respondError(c, status, msg)
	case errors.As(err, &fse):
		return respondError(c, http.StatusInternalServerError,
			"The frame now uses the new password, but the server could not save it ("+fse.Err.Error()+"). "+
				"Enter the new password under \"Frame password\" and save, or the server cannot reach the frame.")
	}
	return respondError(c, http.StatusInternalServerError, err.Error())
}

// framePasswordErrorResponse turns a refused frame password change into a
// status and a message the webapp shows as is. Every message says what the
// stored password is now, because that is what the user most needs to know.
func framePasswordErrorResponse(e *service.FramePasswordError) (int, string) {
	const unchanged = " Nothing was changed."
	switch e.Kind {
	case service.FrameNoHost:
		return http.StatusBadRequest, "This device has no host, so the server cannot reach the frame." + unchanged
	case service.FrameWrongPassword:
		// 409, not 401: see ChangeFramePassword.
		msg := "The frame rejected the password this server has for it, so it would not accept a new one."
		if e.NoneStored {
			msg = "The frame already requires a password, and this server has none stored for it."
		}
		return http.StatusConflict, msg + unchanged +
			" Enter the frame's current password under \"Frame password\" and save, then try again."
	case service.FrameLockedOut:
		msg := "The frame is refusing password attempts from this server after too many wrong ones."
		if e.RetryAfter != "" {
			msg += " Try again in " + e.RetryAfter + " seconds."
		} else {
			msg += " Try again later."
		}
		return http.StatusTooManyRequests, msg + unchanged
	case service.FrameRefused:
		return http.StatusBadGateway, "The frame refused the change: " + e.Err.Error() + "." + unchanged
	case service.FrameOutcomeUnknown:
		// Not "Nothing was changed": that may be false here.
		return http.StatusGatewayTimeout, "The frame stopped answering during the change, so it is not known whether it now has the new password. " +
			"The server still uses the old one. If the frame no longer responds to the server, enter the new password under \"Frame password\" and save."
	case service.FrameUnsupported:
		return http.StatusBadGateway, "The frame's firmware does not support a password. Update the firmware first." + unchanged
	default:
		return http.StatusBadGateway, "Could not reach the frame: " + e.Err.Error() + "." + unchanged
	}
}

// PUT /api/devices/:id
// Updates server-owned + shared fields only. Dimensions / board name
// come from POST /api/devices/:id/refresh.
func (h *DeviceHandler) UpdateDevice(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Name            string  `json:"name"`
		Host            string  `json:"host"`
		Orientation     string  `json:"orientation"`
		EnableCollage   bool    `json:"enable_collage"`
		ShowDate        bool    `json:"show_date"`
		ShowPhotoDate   bool    `json:"show_photo_date"`
		ShowWeather     bool    `json:"show_weather"`
		WeatherLat      float64 `json:"weather_lat"`
		WeatherLon      float64 `json:"weather_lon"`
		AIProvider      string  `json:"ai_provider"`
		AIModel         string  `json:"ai_model"`
		AIPrompt        string  `json:"ai_prompt"`
		Layout          string  `json:"layout"`
		DisplayMode     string  `json:"display_mode"`
		BackgroundColor string  `json:"background_color"`
		ShowCalendar    bool    `json:"show_calendar"`
		CalendarID      string  `json:"calendar_id"`
		// The Google Calendar connection CalendarID belongs to (nil or 0:
		// the first connected account).
		CalendarConnectionID *uint  `json:"calendar_connection_id"`
		DateFormat           string `json:"date_format"`
		Source               string `json:"source"`
		// The connection of Source the frame draws from (nil or 0: every
		// connection of that source). Ignored for built-in sources.
		ImageConnectionID *uint `json:"image_connection_id"`
		// Calendar events the layout shows (0: the layout's default; nil:
		// unchanged, for clients that predate the setting).
		MaxCalendarEvents *int `json:"max_calendar_events"`
		// One of the model.Rotation* orders (nil: unchanged, for clients
		// that predate the setting).
		RotationOrder *string `json:"rotation_order"`
		// The addresses url_proxy shows (nil: unchanged, likewise).
		ImageURLs *[]string `json:"image_urls"`
		// The page it shows: null or 0 for the standard one (absent: unchanged,
		// likewise)
		PageID service.PageChoice `json:"page_id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if err := service.CheckPageChoice(h.db, uint(id), req.PageID); err != nil {
		return respondPageError(c, err)
	}
	if req.MaxCalendarEvents != nil {
		if err := validateMaxCalendarEvents(*req.MaxCalendarEvents); err != nil {
			return respondError(c, http.StatusBadRequest, err.Error())
		}
	}
	if req.RotationOrder != nil && model.KnownRotationOrder(*req.RotationOrder) == "" {
		return respondError(c, http.StatusBadRequest,
			"rotation_order must be random, oldest_first or newest_first")
	}
	var imageURLs model.URLList
	if req.ImageURLs != nil {
		var err error
		if imageURLs, err = model.CheckedURLs(*req.ImageURLs); err != nil {
			return respondError(c, http.StatusBadRequest, "image_urls: "+err.Error())
		}
	}

	if req.Layout == "" {
		req.Layout = model.LayoutPhotoOverlay
	}
	imageConn, err := service.ImageConnectionFor(h.db, req.Source, req.ImageConnectionID)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "image_connection_id: "+err.Error())
	}

	device, err := h.deviceService.UpdateDevice(uint(id), req.Name, req.Host, req.Orientation, req.EnableCollage, req.ShowDate, req.ShowPhotoDate, req.ShowWeather, req.WeatherLat, req.WeatherLon, req.AIProvider, req.AIModel, req.AIPrompt, req.Layout, req.DisplayMode, req.ShowCalendar, req.CalendarID, req.DateFormat)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	// Per-device image source + fit-mode background color for the unified
	// /image endpoint (kept out of the long UpdateDevice signature; persisted
	// directly).
	calendarConn := req.CalendarConnectionID
	if calendarConn != nil && *calendarConn == 0 {
		calendarConn = nil
	}
	fields := map[string]interface{}{
		"source":                 req.Source,
		"image_connection_id":    imageConn,
		"background_color":       req.BackgroundColor,
		"calendar_connection_id": calendarConn,
	}
	if req.MaxCalendarEvents != nil {
		fields["max_calendar_events"] = *req.MaxCalendarEvents
	}
	if req.RotationOrder != nil {
		fields["rotation_order"] = *req.RotationOrder
	}
	if req.ImageURLs != nil {
		fields["image_urls"] = imageURLs
	}
	if req.PageID.Set {
		if req.PageID.ID != nil && *req.PageID.ID == 0 {
			req.PageID.ID = nil
		}
		fields["page_id"] = req.PageID.ID
	}
	if err := h.db.Model(device).Updates(fields).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	if req.PageID.Set {
		device.PageID = req.PageID.ID
	}
	if req.MaxCalendarEvents != nil {
		device.MaxCalendarEvents = *req.MaxCalendarEvents
	}
	if req.RotationOrder != nil {
		device.RotationOrder = *req.RotationOrder
	}
	if req.ImageURLs != nil {
		device.ImageURLs = imageURLs
	}
	device.Source = req.Source
	device.ImageConnectionID = imageConn
	device.BackgroundColor = req.BackgroundColor
	device.CalendarConnectionID = calendarConn
	// Album selections of other sources and connections stay as they are:
	// they are remembered for when the frame is switched back.
	device.DeviceConfig = service.StripWakeConfig(device.DeviceConfig)
	return c.JSON(http.StatusOK, device)
}

// validateMaxCalendarEvents accepts 0 (the layout's default) up to
// model.MaxCalendarEventsLimit.
func validateMaxCalendarEvents(n int) error {
	if n < 0 || n > model.MaxCalendarEventsLimit {
		return fmt.Errorf("max_calendar_events must be 0 (automatic) to %d", model.MaxCalendarEventsLimit)
	}
	return nil
}

// POST /api/devices/:id/refresh
// Pulls dimensions, board name, config, processing settings, and palette
// from the device. Requires the device to be online.
func (h *DeviceHandler) RefreshDevice(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	device, err := h.deviceService.RefreshDeviceFromHardware(uint(id))
	if err != nil {
		if done, rerr := respondFrameAuthError(c, err, "read the device's settings"); done {
			return rerr
		}
		errMsg := err.Error()
		if strings.Contains(errMsg, "failed to fetch") {
			return respondError(c, http.StatusServiceUnavailable, errMsg)
		}
		return respondError(c, http.StatusInternalServerError, errMsg)
	}
	return c.JSON(http.StatusOK, device)
}

// DELETE /api/devices/:id
func (h *DeviceHandler) DeleteDevice(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.deviceService.DeleteDevice(uint(id)); err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "deleted"})
}

// GetDevicePicture serves a small JPEG of the picture last sent to a frame,
// which its picture_at dates. With ?size=large it is as large as the panel, if
// that was kept.
// GET /api/devices/:id/picture
func (h *DeviceHandler) GetDevicePicture(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	if c.QueryParam("size") == "large" {
		return serveSent(c, h.deviceService.LargePicturePath(uint(id)))
	}
	return serveSent(c, h.deviceService.PicturePath(uint(id)))
}

// GetDevicePhoto serves the photo that picture was made from, without the
// frame's date, weather and events, which its photo_at dates.
// GET /api/devices/:id/photo
func (h *DeviceHandler) GetDevicePhoto(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	return serveSent(c, h.deviceService.PhotoPath(uint(id)))
}

func serveSent(c echo.Context, path string) error {
	if path == "" {
		return respondError(c, http.StatusNotFound, "no picture was sent to this frame yet")
	}
	c.Response().Header().Set("Cache-Control", "private, no-cache")
	return c.File(path)
}

// POST /api/devices/:id/wake uses only the cached target. No HTTP to a sleeping frame.
func (h *DeviceHandler) WakeDevice(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	var d model.Device
	if err := h.db.First(&d, id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return respondError(c, http.StatusNotFound, "device not found")
	} else if err != nil {
		return respondError(c, http.StatusInternalServerError, "could not read device")
	}
	if !d.BTWakeReady {
		return respondError(c, http.StatusConflict, "configure Bluetooth wake on the frame and sync from device")
	}
	if err := h.deviceService.SignalWake(c.Request().Context(), d); err != nil {
		log.Printf("Bluetooth wake for device %d: %v", id, err)
		return respondError(c, wakeFailureStatus(err), btwake.Reason(err))
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "sent"})
}

func wakeFailureStatus(err error) int {
	switch {
	case errors.Is(err, btwake.ErrBusy), errors.Is(err, btwake.ErrConnected):
		return http.StatusConflict
	case errors.Is(err, btwake.ErrRelease):
		return http.StatusBadGateway
	case errors.Is(err, btwake.ErrNotOnline), errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout
	case errors.Is(err, btwake.ErrUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadGateway
	}
}

// POST /api/devices/:id/push
func (h *DeviceHandler) PushToDevice(c echo.Context) error {
	deviceID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	// A gallery image only. This used to take a path too, and pushed whatever
	// file on the server it named -- to any host registered as a device.
	var req struct {
		ImageID uint `json:"image_id"`
		// Or a page of the frame that has no photo
		PageID uint `json:"page_id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if req.PageID != 0 {
		err := h.deviceService.PushPage(c.Request().Context(), uint(deviceID), req.PageID)
		switch {
		case errors.Is(err, service.ErrDeviceNotFound):
			return respondError(c, http.StatusNotFound, "device not found")
		case errors.Is(err, service.ErrInvalidPage), errors.Is(err, service.ErrPageNotFound):
			return respondPageError(c, err)
		}
		return respondPushed(c, err, "page")
	}
	if req.ImageID == 0 {
		return respondError(c, http.StatusBadRequest, "image_id required")
	}

	var imagePath string
	var tempFile string // If we create a temp file, we must clean it up

	var img model.Image
	if err := h.db.First(&img, req.ImageID).Error; err != nil {
		return respondError(c, http.StatusNotFound, "image not found")
	}

	// Library sources keep the photo on the remote server: download it
	// from the connection it came from into a temp file.
	var remote func() ([]byte, error)
	switch img.Source {
	case model.SourceSynologyPhotos:
		remote = func() ([]byte, error) {
			// The Synology photo id lives in ExternalID, matching the serving path.
			synoID, err := strconv.Atoi(img.ExternalID)
			if err != nil {
				return nil, fmt.Errorf("invalid synology photo id %q: %v", img.ExternalID, err)
			}
			svc, err := h.conns.SynologyForImage(img)
			if err != nil {
				return nil, err
			}
			return svc.DownloadPhoto(synoID)
		}
	case model.SourceImmich:
		remote = func() ([]byte, error) {
			svc, err := h.conns.ImmichForImage(img)
			if err != nil {
				return nil, err
			}
			return svc.DownloadPhoto(img.ExternalID)
		}
	case model.SourceNextcloudMemories:
		remote = func() ([]byte, error) {
			svc, err := h.conns.NextcloudForImage(img)
			if err != nil {
				return nil, err
			}
			return svc.DownloadPhoto(img.ExternalID)
		}
	}

	if remote != nil {
		data, err := remote()
		if err != nil {
			return respondError(c, http.StatusInternalServerError, fmt.Sprintf("failed to download %s photo: %v", img.Source, err))
		}
		tmp, err := ioutil.TempFile("", "library_push_*.jpg")
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to create temp file")
		}
		defer os.Remove(tmp.Name())
		tempFile = tmp.Name()

		if _, err := tmp.Write(data); err != nil {
			tmp.Close()
			return respondError(c, http.StatusInternalServerError, "failed to write temp file")
		}
		tmp.Close()
		imagePath = tempFile
	} else if strings.HasPrefix(img.FilePath, "http://") || strings.HasPrefix(img.FilePath, "https://") {
		// Topic sources (unsplash, pexels) store a remote image URL in
		// FilePath rather than a local file — fetch it to a temp file.
		resp, err := imageops.Download.Get(img.FilePath)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, fmt.Sprintf("failed to download photo: %v", err))
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return respondError(c, http.StatusInternalServerError, fmt.Sprintf("failed to download photo: status %d", resp.StatusCode))
		}
		data, err := imageops.ReadLimited(resp.Body)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, fmt.Sprintf("failed to read photo: %v", err))
		}

		tmp, err := ioutil.TempFile("", "url_push_*.jpg")
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to create temp file")
		}
		defer os.Remove(tmp.Name())
		tempFile = tmp.Name()

		if _, err := tmp.Write(data); err != nil {
			tmp.Close()
			return respondError(c, http.StatusInternalServerError, "failed to write temp file")
		}
		tmp.Close()
		imagePath = tempFile
	} else {
		imagePath = img.FilePath
	}

	if imagePath == "" {
		return respondError(c, http.StatusBadRequest, "image path or id required")
	}

	if _, err := os.Stat(imagePath); os.IsNotExist(err) {
		return respondError(c, http.StatusNotFound, "image file not found on server")
	}

	// Push
	taken := service.PhotoTaken{At: img.PhotoTakenAt, Local: img.PhotoDateLocal}
	return respondPushed(c, h.deviceService.PushToDevice(c.Request().Context(), uint(deviceID), imagePath, taken), "photo")
}

// respondPushed answers for a push of a photo or a page that ended with err.
func respondPushed(c echo.Context, err error, what string) error {
	if err != nil {
		if done, rerr := respondFrameAuthError(c, err, "push the image"); done {
			return rerr
		}
		var asleep *btwake.AsleepError
		if errors.As(err, &asleep) {
			return respondError(c, wakeFailureStatus(err), asleep.Error())
		}
		errMsg := err.Error()
		if strings.Contains(errMsg, "not reachable") || strings.Contains(errMsg, "failed to resolve") {
			return respondError(c, http.StatusServiceUnavailable,
				"Device is not reachable. Please ensure the device is online and accessible.")

		}
		// Such as a frame installing an update: its own words say what to do
		var refused *photoframe.StatusError
		if errors.As(err, &refused) && refused.Message != "" {
			status := http.StatusInternalServerError
			if refused.StatusCode == http.StatusServiceUnavailable {
				status = http.StatusServiceUnavailable
			}
			return respondError(c, status, "The frame couldn't show the "+what+": "+refused.Message)
		}
		return respondError(c, http.StatusInternalServerError, fmt.Sprintf("push failed: %v", err))
	}

	return c.JSON(http.StatusOK, map[string]string{"status": "pushed"})
}

// ListAlbums returns persisted source albums, optionally filtered by
// ?source=, ?connection_id= and ?synced=true. Feeds the device album picker
// and gallery chips. Each album carries the name of its connection so the
// picker can tell two servers' albums apart.
// GET /api/albums
func (h *DeviceHandler) ListAlbums(c echo.Context) error {
	q := h.db.Model(&model.Album{})
	if src := c.QueryParam("source"); src != "" {
		q = q.Where("source = ?", src)
	}
	if cid := c.QueryParam("connection_id"); cid != "" {
		id, err := strconv.Atoi(cid)
		if err != nil {
			return respondError(c, http.StatusBadRequest, "invalid connection_id")
		}
		q = q.Where("connection_id = ?", id)
	}
	if c.QueryParam("synced") == "true" {
		q = q.Where("sync_enabled = ?", true)
	}
	var albums []model.Album
	if err := q.Order("name").Find(&albums).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	var conns []model.Connection
	h.db.Select("id", "name").Find(&conns)
	connName := make(map[uint]string, len(conns))
	for _, cn := range conns {
		connName[cn.ID] = cn.Name
	}
	for i := range albums {
		if albums[i].ConnectionID != nil {
			albums[i].ConnectionName = connName[*albums[i].ConnectionID]
		}
	}
	// Report the LIVE photo count (memberships joined to existing images) rather
	// than the cached Album.asset_count, which can go stale when images are
	// removed (cleared, or an album emptied/deleted upstream). One grouped query
	// instead of a COUNT per album.
	photos := service.AlbumSummaries(h.db)
	for i := range albums {
		if has, ok := photos[albums[i].ID]; ok {
			newest := has.Newest()
			albums[i].AssetCount, albums[i].NewestPhotoAt = has.Count, &newest
		}
	}
	return c.JSON(http.StatusOK, albums)
}

// GetDeviceAlbums returns the album IDs a device is bound to, optionally
// scoped to ?source=.
// GET /api/devices/:id/albums
func (h *DeviceHandler) GetDeviceAlbums(c echo.Context) error {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	q := h.db.Model(&model.DeviceAlbumMapping{}).
		Joins("JOIN albums ON albums.id = device_album_mappings.album_id").
		Where("device_album_mappings.device_id = ?", id)
	if src := c.QueryParam("source"); src != "" {
		q = q.Where("albums.source = ?", src)
	}
	ids := []uint{}
	if err := q.Pluck("device_album_mappings.album_id", &ids).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"album_ids": ids})
}

// UpdateDeviceAlbums replaces a device's album bindings for one source.
// PUT /api/devices/:id/albums  body: {source, album_ids:[]}
func (h *DeviceHandler) UpdateDeviceAlbums(c echo.Context) error {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	var req struct {
		Source   string `json:"source"`
		AlbumIDs []uint `json:"album_ids"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if req.Source == "" {
		return respondError(c, http.StatusBadRequest, "source required")
	}
	err = h.db.Transaction(func(tx *gorm.DB) error {
		// Replace mappings for this device scoped to the given source only.
		sub := tx.Model(&model.Album{}).Select("id").Where("source = ?", req.Source)
		if e := tx.Where("device_id = ? AND album_id IN (?)", id, sub).
			Delete(&model.DeviceAlbumMapping{}).Error; e != nil {
			return e
		}
		for _, aid := range req.AlbumIDs {
			var album model.Album
			if e := tx.Where("id = ? AND source = ?", aid, req.Source).First(&album).Error; e != nil {
				return fmt.Errorf("album %d not found for source %s", aid, req.Source)
			}
			if e := tx.Create(&model.DeviceAlbumMapping{DeviceID: uint(id), AlbumID: aid}).Error; e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}

// UpdateScheduleBinding points one schedule of the frame at its own photo
// source, or back at the frame's settings with source "", and at its own page.
// PUT /api/devices/:id/schedules/:sid  body: {source, image_connection_id,
// rotation_order, ai_provider, ai_model, ai_prompt, image_urls, page_id}: null
// is the frame's page, 0 the standard one; without page_id it stays. Without
// ai_prompt or image_urls the schedule keeps its own, and an empty one is the
// frame's.
func (h *DeviceHandler) UpdateScheduleBinding(c echo.Context) error {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid device id")
	}
	var device model.Device
	if err := h.db.First(&device, id).Error; err != nil {
		return respondError(c, http.StatusNotFound, "device not found")
	}
	var req struct {
		Source            string `json:"source"`
		ImageConnectionID *uint  `json:"image_connection_id"`
		RotationOrder     string `json:"rotation_order"`

		AIProvider string  `json:"ai_provider"`
		AIModel    string  `json:"ai_model"`
		AIPrompt   *string `json:"ai_prompt"`

		ImageURLs *[]string `json:"image_urls"`

		PageID service.PageChoice `json:"page_id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	var ai *service.ScheduleAI
	if req.AIPrompt != nil {
		ai = &service.ScheduleAI{Provider: req.AIProvider, Model: req.AIModel, Prompt: *req.AIPrompt}
	}
	var b *model.DeviceScheduleBinding
	err = h.db.Transaction(func(tx *gorm.DB) error {
		var err error
		b, err = service.SetScheduleBinding(tx, device.ID, c.Param("sid"), req.Source, req.ImageConnectionID, req.RotationOrder, ai, req.ImageURLs)
		if err == nil && req.PageID.Set {
			b, err = service.SetSchedulePage(tx, device.ID, c.Param("sid"), req.PageID.ID)
		}
		return err
	})
	if err != nil {
		return respondPageError(c, err)
	}
	if b == nil {
		return c.JSON(http.StatusOK, map[string]string{"status": "cleared"})
	}
	return c.JSON(http.StatusOK, b)
}

// scheduleBinding loads the binding a schedule album request names.
func (h *DeviceHandler) scheduleBinding(c echo.Context) (*model.DeviceScheduleBinding, error) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return nil, respondError(c, http.StatusBadRequest, "invalid device id")
	}
	var b model.DeviceScheduleBinding
	if err := h.db.Where("device_id = ? AND schedule_id = ?", id, c.Param("sid")).Take(&b).Error; err != nil {
		return nil, respondError(c, http.StatusNotFound, "this schedule has no photo source of its own")
	}
	return &b, nil
}

// GetScheduleAlbums returns the album IDs a bound schedule draws from,
// optionally scoped to ?source=.
// GET /api/devices/:id/schedules/:sid/albums
func (h *DeviceHandler) GetScheduleAlbums(c echo.Context) error {
	b, err := h.scheduleBinding(c)
	if b == nil {
		return err
	}
	q := h.db.Model(&model.DeviceScheduleAlbumMapping{}).
		Joins("JOIN albums ON albums.id = device_schedule_album_mappings.album_id").
		Where("device_schedule_album_mappings.device_id = ? AND device_schedule_album_mappings.schedule_id = ?",
			b.DeviceID, b.ScheduleID)
	if src := c.QueryParam("source"); src != "" {
		q = q.Where("albums.source = ?", src)
	}
	ids := []uint{}
	if err := q.Pluck("device_schedule_album_mappings.album_id", &ids).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]interface{}{"album_ids": ids})
}

// UpdateScheduleAlbums replaces a bound schedule's albums for one source.
// PUT /api/devices/:id/schedules/:sid/albums  body: {source, album_ids:[]}
func (h *DeviceHandler) UpdateScheduleAlbums(c echo.Context) error {
	b, err := h.scheduleBinding(c)
	if b == nil {
		return err
	}
	var req struct {
		Source   string `json:"source"`
		AlbumIDs []uint `json:"album_ids"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if req.Source == "" {
		return respondError(c, http.StatusBadRequest, "source required")
	}
	err = h.db.Transaction(func(tx *gorm.DB) error {
		sub := tx.Model(&model.Album{}).Select("id").Where("source = ?", req.Source)
		if e := tx.Where("device_id = ? AND schedule_id = ? AND album_id IN (?)", b.DeviceID, b.ScheduleID, sub).
			Delete(&model.DeviceScheduleAlbumMapping{}).Error; e != nil {
			return e
		}
		for _, aid := range req.AlbumIDs {
			var album model.Album
			if e := tx.Where("id = ? AND source = ?", aid, req.Source).First(&album).Error; e != nil {
				return fmt.Errorf("album %d not found for source %s", aid, req.Source)
			}
			m := model.DeviceScheduleAlbumMapping{DeviceID: b.DeviceID, ScheduleID: b.ScheduleID, AlbumID: aid}
			if e := tx.Create(&m).Error; e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}
