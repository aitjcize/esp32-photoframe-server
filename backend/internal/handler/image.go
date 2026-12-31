package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"math"

	_ "image/jpeg"

	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/gcalendar"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// ImageHandlerDeps is the dependency bundle the handler needs at construction.
// Photo-library backends (synology, immich, google, on-disk gallery) live
// inside their respective imagesource plugins now — the handler itself
// only needs DB access for device lookup / history, the renderer for
// overlays, the processor for dithering, the weather/calendar clients for
// overlay data, the auth service, and the registered source registry.
type ImageHandlerDeps struct {
	Settings  *service.SettingsService
	Renderer  *service.RendererService
	Processor *service.ProcessorService
	// Connections resolves the Google Calendar account a frame shows.
	Connections *service.ConnectionManager
	Sources     *imagesource.Registry
	Weather     *weather.Client
	Auth        *service.AuthService
	// Waker wakes a sleeping frame before a push.
	Waker   *service.FrameWaker
	DB      *gorm.DB
	DataDir string
	// Pictures keeps what was last sent to each frame.
	Pictures *service.FramePictures
}

type ImageHandler struct {
	otaDeliveries sync.Map // channelTarget -> retry deadline
	// When each frame was last asked to stay up for a pull of its schedules
	// that hasn't succeeded since (see mayPull)
	pullsMu   sync.Mutex
	pulls     map[uint]time.Time
	otaProbes map[uint]time.Time // last attempt to learn a channel-capable frame's ID
	// The frames a pull is running for: one at a time
	pulling map[uint]bool

	settings    *service.SettingsService
	renderer    *service.RendererService
	processor   *service.ProcessorService
	connections *service.ConnectionManager
	sources     *imagesource.Registry
	weather     *weather.Client
	auth        *service.AuthService
	waker       *service.FrameWaker
	db          *gorm.DB
	dataDir     string
	pictures    *service.FramePictures
}

func NewImageHandler(deps ImageHandlerDeps) *ImageHandler {
	return &ImageHandler{
		settings:    deps.Settings,
		renderer:    deps.Renderer,
		processor:   deps.Processor,
		connections: deps.Connections,
		sources:     deps.Sources,
		weather:     deps.Weather,
		auth:        deps.Auth,
		waker:       deps.Waker,
		db:          deps.DB,
		dataDir:     deps.DataDir,
		pictures:    deps.Pictures,
	}
}

// deviceBaseURL returns the base URL devices use to reach this server: the
// admin-configured "Server URL for devices" setting when set, otherwise
// derived from the incoming request (honoring X-Forwarded-Proto so URLs
// behind a TLS-terminating reverse proxy keep the https scheme).
func (h *ImageHandler) deviceBaseURL(c echo.Context) string {
	if base, err := h.settings.Get("device_image_base_url"); err == nil {
		if base = strings.TrimRight(strings.TrimSpace(base), "/"); base != "" {
			return base
		}
	}
	scheme := "http"
	if c.Request().TLS != nil || c.Request().Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + c.Request().Host
}

// identifyDevice resolves the requesting device SOLELY from its per-device
// token (the device_id set by the auth middleware). The previous X-Hostname /
// client-IP fallbacks were client-spoofable and have been removed — the token
// is the single source of truth. Returns the device and whether one was found.
func (h *ImageHandler) identifyDevice(c echo.Context) (model.Device, bool) {
	var device model.Device
	if devID, ok := c.Get("device_id").(uint); ok && devID > 0 {
		if err := h.db.First(&device, devID).Error; err == nil {
			return device, true
		}
	}
	return device, false
}

func (h *ImageHandler) ServeImage(c echo.Context) error {
	// 1. Identify the device from its token (the single source of truth).
	device, deviceFound := h.identifyDevice(c)

	if deviceFound && device.Host != "" {
		// A device token reports the current channel. Only an admin can queue a change.
		ch := c.Request().Header.Get("X-OTA-Channel")
		discover := photoframe.ValidChannel(ch) && (device.OTADeviceID == "" || device.OTAChannel == "")
		if photoframe.ValidChannel(ch) && ch != device.OTAChannel && device.PendingOTAChannel == "" && (device.OTAChannel != "" || device.OTADeviceID == "") {
			h.db.Model(&model.Device{}).Where("id = ? AND host = ? AND ota_channel = ? AND ota_device_id = ? AND pending_ota_channel = ''", device.ID, device.Host, device.OTAChannel, device.OTADeviceID).UpdateColumn("ota_channel", ch)
		}
		if !device.AuthRequired && (device.PendingOTAChannel != "" || (discover && h.mayProbeChannel(device.ID, time.Now()))) {
			c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
			// Count from the response, since generating a picture may take minutes.
			defer h.deliverChannel(device.ID, device.Host)
		}
	}

	// Record what the frame reports with each fetch (battery level and
	// firmware version), so the dashboard can show the last known state
	// even while the frame sleeps.
	if deviceFound {
		updates := map[string]interface{}{}
		battery, err := strconv.Atoi(c.Request().Header.Get("X-Battery-Percentage"))
		if err != nil {
			battery = -1
		}
		heardFrom(updates, battery, c.Request().Header.Get("X-Firmware-Version"))
		// It reports only its sleep after a scheduled wake; without its reports
		// it would count as up long after. Not known is taken for reporting.
		if device.ReportedState != "" {
			updates["reported_state"] = ""
			if u, known := service.StatusURLOf(device.DeviceConfig); !known || service.IsFrameStatusURL(u) {
				updates["reported_state"] = model.FrameOnline
			}
		}
		// The display type is otherwise only read when the device is added or
		// refreshed from hardware, and stays unknown if it was unreachable then
		if dt := model.KnownDisplayType(c.Request().Header.Get("X-Display-Type")); dt != "" && dt != device.DisplayType {
			updates["display_type"] = dt
			device.DisplayType = dt
		}
		if uerr := h.db.Model(&model.Device{}).Where("id = ?", device.ID).Updates(updates).Error; uerr != nil {
			log.Printf("Failed to store reported state for device %d: %v", device.ID, uerr)
		}
	}

	// The image source is ALWAYS the device's server-side assignment. The
	// /image/<source> path param is deliberately IGNORED so a device can never
	// be served a source that isn't assigned to it. (Legacy /image/<source>
	// URLs still route here for older firmware — the param is simply ignored.)
	// A device with no source set gets a 400 until it's configured server-side.
	source := ""
	if deviceFound {
		// The schedule in force may draw from its own source (this request only)
		service.ApplyScheduleBinding(h.db, &device, c.Request().Header.Get("X-Rotation-Schedule"))
		source = device.Source
	}
	if source == "" {
		if deviceFound {
			h.pushWithoutImage(c, device)
		}
		return respondError(c, http.StatusBadRequest,
			"no image source configured for this device — set the device's Image Source in the server")
	}

	// Native resolution of the device panel
	nativeW, nativeH := 800, 480
	// Logical resolution for image generation (respects orientation)
	logicalW, logicalH := 800, 480

	showDate := false
	showPhotoDate := false
	showWeather := false
	var lat, lon float64

	if deviceFound {
		nativeW = device.Width
		nativeH = device.Height
		logicalW, logicalH = nativeW, nativeH

		showDate = device.ShowDate
		showPhotoDate = device.ShowPhotoDate
		showWeather = device.ShowWeather
		lat = device.WeatherLat
		lon = device.WeatherLon
	}

	// ALWAYS overrides logical resolution/orientation from Headers if present
	if wStr := c.Request().Header.Get("X-Display-Width"); wStr != "" {
		if w, err := strconv.Atoi(wStr); err == nil && w > 0 && w <= maxDisplayDim {
			logicalW = w
			nativeW = w
			if deviceFound && device.Width != w {
				device.Width = w
				h.db.Model(&device).Update("width", w)
			}
		}
	}
	if hStr := c.Request().Header.Get("X-Display-Height"); hStr != "" {
		if he, err := strconv.Atoi(hStr); err == nil && he > 0 && he <= maxDisplayDim {
			logicalH = he
			nativeH = he
			if deviceFound && device.Height != he {
				device.Height = he
				h.db.Model(&device).Update("height", he)
			}
		}
	}
	// A size stored before the header was bounded can't drive rendering either
	if nativeW > maxDisplayDim || nativeH > maxDisplayDim {
		return respondError(c, http.StatusBadRequest, "display size out of range")
	}

	// Determine effective orientation from header or device config
	orientation := ""
	if oStr := c.Request().Header.Get("X-Display-Orientation"); oStr != "" {
		orientation = oStr
		// Persist orientation update to database if it changed
		if deviceFound && device.Orientation != oStr {
			device.Orientation = oStr
			h.db.Model(&device).Update("orientation", oStr)
		}
	} else if deviceFound {
		orientation = device.Orientation
	}

	// Swap logical dimensions to match orientation (used for overlays and collage)
	if orientation == "portrait" && logicalW > logicalH {
		logicalW, logicalH = logicalH, logicalW
	} else if orientation == "landscape" && logicalW < logicalH {
		logicalW, logicalH = logicalH, logicalW
	}

	// Parse X-Processing-Settings early: the firmware's synced scaleMode
	// decides the layout for both the overlay renderer and the converter.
	var settings *photoframe.ProcessingSettings
	if settingsStr := c.Request().Header.Get("X-Processing-Settings"); settingsStr != "" {
		settings = &photoframe.ProcessingSettings{}
		if err := json.Unmarshal([]byte(settingsStr), settings); err != nil {
			fmt.Printf("Failed to parse X-Processing-Settings header: %v\n", err)
			settings = nil
		}
	}

	// During a pending config sync (the device hasn't pulled the latest
	// server-side edit yet) the header carries the device's OLD layout;
	// substitute the newer server-stored values so this render doesn't put a
	// stale layout on the panel until the next rotation.
	if deviceFound && settings != nil {
		deviceTS, tsErr := strconv.ParseInt(c.Request().Header.Get("X-Config-Last-Updated"), 10, 64)
		if tsErr == nil && deviceTS < device.ConfigLastUpdated {
			if raw := strings.TrimSpace(device.DeviceProcessingSettings); raw != "" && raw != "{}" {
				var stored photoframe.ProcessingSettings
				if err := json.Unmarshal([]byte(raw), &stored); err == nil {
					settings.ScaleMode = stored.ScaleMode
					settings.BackgroundColor = stored.BackgroundColor
				}
			}
		}
	}

	layout := model.LayoutPhotoOverlay
	displayMode := "cover"
	backgroundColor := ""
	showCalendar := false

	if deviceFound {
		if device.Layout != "" {
			layout = device.Layout
		}
		// Legacy server-side fields double as the fallback for firmware that
		// predates the device-synced scaleMode
		if device.DisplayMode != "" {
			displayMode = device.DisplayMode
		}
		backgroundColor = device.BackgroundColor
		showCalendar = device.ShowCalendar
	}
	if settings != nil && settings.ScaleMode != "" {
		displayMode = settings.ScaleMode
	}
	if settings != nil && settings.BackgroundColor != "" {
		backgroundColor = settings.BackgroundColor
	}

	var img image.Image
	var err error
	var photoTakenAt *time.Time

	// 1.5. Get Device History for Exclusion
	var excludeIDs []uint
	if deviceFound {
		// History retention: ensure we don't repeat recent 50 images
		// Get last 50 served images for this device
		var history []model.DeviceHistory
		if err := h.db.Where("device_id = ?", device.ID).
			Order("served_at desc").
			Limit(50).
			Find(&history).Error; err == nil {
			for _, h := range history {
				excludeIDs = append(excludeIDs, h.ImageID)
			}
		}
	}

	// All image sources — synthetic (AI, fractal, DLA) and library-backed
	// (gallery, immich, synology, google_photos, url_proxy) — flow through
	// the unified imagesource.Registry.
	if !h.sources.Has(source) {
		if deviceFound {
			h.pushWithoutImage(c, device)
		}
		return respondError(c, http.StatusNotFound, "invalid source")
	}
	var devicePtr *model.Device
	if deviceFound {
		devicePtr = &device
	}
	sourceResp, err := h.sources.Fetch(source, &imagesource.Request{
		Device:       devicePtr,
		Source:       source,
		Width:        logicalW,
		Height:       logicalH,
		NativeWidth:  nativeW,
		NativeHeight: nativeH,
		Orientation:  orientation,
		ExcludeIDs:   excludeIDs,
	})
	if err != nil {
		// No picture to carry an edit the frame lacks, which may be what
		// moves it off this pool
		if deviceFound {
			h.pushWithoutImage(c, device)
		}
		if strings.Contains(err.Error(), "invalid source filter") {
			return respondError(c, http.StatusNotFound, "invalid source")
		}
		if errors.Is(err, gorm.ErrRecordNotFound) || strings.Contains(err.Error(), "record not found") {
			return respondError(c, http.StatusNotFound, "no photos found for this device")
		}
		return respondError(c, http.StatusInternalServerError, "failed to fetch photo: "+err.Error())
	}
	img = sourceResp.Image
	var smallPhoto []byte
	if deviceFound {
		smallPhoto = service.SmallPhoto(sourceResp.OnePhoto())
	}
	sourceResp.First = nil // Not needed in full any more
	servedImageIDs := sourceResp.ImageIDs
	photoDateLocal := false
	if sourceResp.PhotoTakenAt != nil {
		photoTakenAt = sourceResp.PhotoTakenAt
		photoDateLocal = sourceResp.PhotoDateLocal
	}

	// If the source asked to bypass post-processing, encode straight to PNG
	// and ship it. The renderer overlay and epaper-image-convert pipeline
	// are skipped — the source already produced a panel-ready image, and
	// CDR / preprocessing would shift its flat color regions.
	if sourceResp.SkipPostProcessing {
		out := img
		if logicalW != nativeW || logicalH != nativeH {
			out = rotate90CW(out)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, out); err != nil {
			return respondError(c, http.StatusInternalServerError, "png encode: "+err.Error())
		}
		body := buf.Bytes()
		if deviceFound {
			h.pictures.Keep(device.ID, service.SmallPicture(img), smallPhoto)
		}

		h.applyConfigSync(c, &device, deviceFound)

		c.Response().Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		return c.Blob(http.StatusOK, "image/png", body)
	}

	// 1.6. Record History
	if deviceFound && len(servedImageIDs) > 0 {
		go service.RecordServedWithCursor(h.db, device.ID, device.ScheduleID, servedImageIDs, sourceResp.CursorID)
	}

	// 2. Render layout (photo + overlay + calendar)
	needsOverlay := showDate || showPhotoDate || showWeather || showCalendar
	var imgWithOverlay image.Image

	if needsOverlay {
		var weatherData *weather.CurrentWeather
		var deviceTimezone string
		if showWeather && lat != 0 && lon != 0 {
			latStr := fmt.Sprintf("%f", lat)
			lonStr := fmt.Sprintf("%f", lon)
			var weatherErr error
			weatherData, weatherErr = h.weather.GetWeather(latStr, lonStr)
			if weatherErr != nil {
				log.Printf("Failed to fetch weather data: %v", weatherErr)
			}
			if weatherData != nil {
				deviceTimezone = weatherData.Timezone
			}
		}

		var events []gcalendar.Event
		if showCalendar && deviceFound && h.connections != nil {
			if cal, err := h.connections.CalendarForDevice(device); err != nil {
				log.Printf("device %d: calendar account: %v", device.ID, err)
			} else if events, err = cal.TodayEvents(device.CalendarID, deviceTimezone); err != nil {
				log.Printf("Failed to fetch calendar events: %v", err)
			}
		}

		var renderErr error
		imgWithOverlay, renderErr = h.renderer.Render(service.RenderOptions{
			Layout:         layout,
			DisplayMode:    displayMode,
			Width:          logicalW,
			Height:         logicalH,
			NativeWidth:    nativeW,
			NativeHeight:   nativeH,
			Photo:          img,
			ShowDate:       showDate,
			ShowPhotoDate:  showPhotoDate,
			PhotoDate:      photoTakenAt,
			PhotoDateLocal: photoDateLocal,
			ShowWeather:    showWeather,
			Weather:        weatherData,
			ShowCalendar:   showCalendar,
			Events:         events,
			MaxEvents:      device.MaxCalendarEvents,
			Timezone:       deviceTimezone,
			DateFormat:     device.DateFormat,
		})
		if renderErr != nil {
			return respondError(c, http.StatusInternalServerError, "render failed: "+renderErr.Error())
		}
	} else {
		imgWithOverlay = service.CropToFaces(img, displayMode, logicalW, logicalH)
	}

	// 3. Tone Mapping + Thumbnail (CLI)
	// Always pass native panel dimensions. The CLI handles orientation
	// internally (swaps dims, processes, rotates output to native layout).
	procOptions := map[string]string{
		"dimension": fmt.Sprintf("%dx%d", nativeW, nativeH),
	}
	if orientation != "" {
		procOptions["orientation"] = orientation
	}
	// Honor the device's fit/cover setting in the CLI. This matters when no
	// overlay is rendered: the raw photo goes straight to epaper-image-convert,
	// which would otherwise default to cover and crop. (With an overlay, the
	// renderer already composed the photo at panel dimensions, so the CLI
	// scale is a no-op either way.)
	procOptions["scale-mode"] = displayMode
	if displayMode == "fit" && backgroundColor != "" {
		procOptions["background-color"] = backgroundColor
	}

	// Format from Accept, else the firmware version (epdgz needs > 2.6.1).
	// A panel that dithers on-device gets PNG from MapProcessingSettings below.
	firmwareVersion := c.Request().Header.Get("X-Firmware-Version")
	accept := strings.Join(c.Request().Header.Values("Accept"), ",")
	procOptions["format"] = photoframe.NegotiateFormat(accept, firmwareVersion)

	// (X-Processing-Settings was parsed above, before the layout decision)

	// 3.6. Parse X-Color-Palette header if present
	var palette *photoframe.Palette
	if paletteStr := c.Request().Header.Get("X-Color-Palette"); paletteStr != "" {
		palette = &photoframe.Palette{}
		if err := json.Unmarshal([]byte(paletteStr), palette); err != nil {
			fmt.Printf("Failed to parse X-Color-Palette header: %v\n", err)
			palette = nil
		}
	}

	// Color model (gray levels, on-device dithering): prefer the
	// device-reported display type, falling back to the board name for
	// firmware that predates the display_type field. Only for a known device.
	colors := service.ColorPalette
	if deviceFound {
		colors = service.ColorModelFor(&device)
	}

	headerOpts := h.processor.MapProcessingSettings(settings, palette, colors)
	for k, v := range headerOpts {
		procOptions[k] = v
	}
	// ProcessImage consumes the "format" option, so read it first.
	pngOutput := procOptions["format"] == photoframe.FormatPNG

	log.Println("Processing image with options: ", procOptions)
	processedBytes, thumbBytes, err := h.processor.ProcessImage(imgWithOverlay, procOptions)
	if err != nil {
		fmt.Printf("Processor failed: %v\n", err)
		return respondError(c, http.StatusInternalServerError, "processor service failed: "+err.Error())
	}

	// 4. Cache Thumbnail & Set Headers
	if thumbBytes != nil {
		if deviceFound {
			h.pictures.Keep(device.ID, thumbBytes, smallPhoto)
		}
		thumbID := fmt.Sprintf("%d", time.Now().UnixNano())
		thumbPath := filepath.Join(h.dataDir, fmt.Sprintf("thumb_%s.jpg", thumbID))

		if err := os.WriteFile(thumbPath, thumbBytes, 0644); err == nil {
			thumbnailUrl := fmt.Sprintf("%s/served-image-thumbnail/%s", h.deviceBaseURL(c), thumbID)
			c.Response().Header().Set("X-Thumbnail-URL", thumbnailUrl)
		} else {
			fmt.Printf("Failed to save served thumbnail: %v\n", err)
		}
	}

	// Lets a frame that saves what it shows replace a repeat instead of adding a copy
	if imageID := lookupServedImageID(h.db, servedImageIDs); imageID != "" {
		c.Response().Header().Set("X-Image-Id", imageID)
	}

	// 5. Config Sync: push config payload if server has newer config
	h.applyConfigSync(c, &device, deviceFound)

	// Set Content-Length header
	c.Response().Header().Set("Content-Length", fmt.Sprintf("%d", len(processedBytes)))

	contentType := photoframe.MediaTypeEPDGZ
	if pngOutput {
		contentType = photoframe.MediaTypePNG
	}
	c.Response().Header().Add("Vary", "Accept")
	return c.Blob(http.StatusOK, contentType, processedBytes)
}

// SyncDeviceConfig handles device config sync.
// The device POSTs its current config; the server stores it and returns its own
// config if it's newer.
// POST /api/device-config/sync
func (h *ImageHandler) SyncDeviceConfig(c echo.Context) error {
	device, deviceFound := h.identifyDevice(c)
	if !deviceFound {
		return respondError(c, http.StatusNotFound, "device not found")
	}

	// Parse request body: { "config": {...}, "processing_settings": {...}, "color_palette": {...}, "config_last_updated": 123 }
	var req struct {
		Config             json.RawMessage `json:"config"`
		ProcessingSettings json.RawMessage `json:"processing_settings"`
		ColorPalette       json.RawMessage `json:"color_palette"`
		ConfigLastUpdated  int64           `json:"config_last_updated"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	// Decided on the row as it is once no push is under way: a failed one
	// restamps its edit past the stamp it left on the frame
	mu := h.frameLock(device.ID)
	mu.Lock()
	defer mu.Unlock()
	if err := h.db.First(&device, device.ID).Error; err != nil {
		return respondError(c, http.StatusNotFound, "device not found")
	}
	// Not settings older than the stored ones, such as an edit saved for the
	// frame and not yet delivered (settings without a version replace them)
	if req.ConfigLastUpdated > 0 && req.ConfigLastUpdated <= device.ConfigLastUpdated {
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":              "kept",
			"config_last_updated": device.ConfigLastUpdated,
		})
	}

	// Store device's config in database
	updates := map[string]interface{}{}
	if len(req.Config) > 0 && len(req.ProcessingSettings) > 0 && len(req.ColorPalette) > 0 {
		updates["config_undelivered"] = false
	}
	if len(req.Config) > 0 {
		// A device token may sync settings but cannot redirect Bluetooth.
		shared := service.StripWakeConfig(string(req.Config))
		req.Config = json.RawMessage(shared)
		updates["device_config"] = string(req.Config)
		updates["frame_config"] = string(req.Config)
		updates["frame_config_version"] = req.ConfigLastUpdated
		updates["schedule_edit_pending"] = false
		if service.StatusURLFilled(string(req.Config)) {
			updates["status_url_filled"] = true
		}
	}
	if len(req.ProcessingSettings) > 0 {
		updates["device_processing_settings"] = string(req.ProcessingSettings)
	}
	if len(req.ColorPalette) > 0 {
		updates["device_color_palette"] = string(req.ColorPalette)
	}
	if req.ConfigLastUpdated > 0 {
		updates["config_last_updated"] = req.ConfigLastUpdated
	}

	// The frame's config replaced any edit pending, and its schedules; not
	// over a save made meanwhile
	if len(updates) > 0 {
		rows, _ := storeThenPrune(h.db, device.ID, string(req.Config), func(tx *gorm.DB) *gorm.DB {
			return tx.Model(&model.Device{}).
				Where("id = ? AND config_last_updated = ? AND device_config = ?",
					device.ID, device.ConfigLastUpdated, device.DeviceConfig).
				Updates(updates)
		})
		if rows > 0 && req.ConfigLastUpdated > 0 {
			device.ConfigLastUpdated = req.ConfigLastUpdated
		}
	}

	// Return server's config if it's newer
	resp := map[string]interface{}{
		"status":              "synced",
		"config_last_updated": device.ConfigLastUpdated,
	}

	return c.JSON(http.StatusOK, resp)
}

// UpdateDeviceConfig updates the server-side device config (called from web UI).
// PUT /api/devices/:id/config
func (h *ImageHandler) UpdateDeviceConfig(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))

	var device model.Device
	if err := h.db.First(&device, uint(id)).Error; err != nil {
		return respondError(c, http.StatusNotFound, "device not found")
	}

	var req struct {
		Config             json.RawMessage `json:"config"`
		ProcessingSettings json.RawMessage `json:"processing_settings"`
		ColorPalette       json.RawMessage `json:"color_palette"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	var configMap map[string]interface{}
	if len(req.Config) > 0 {
		json.Unmarshal(req.Config, &configMap)
	}
	for key, value := range configMap {
		if service.IsWakeWiring(key) {
			return respondError(c, http.StatusBadRequest, "set up the Bluetooth module on the frame; only bt_wake_enabled can be changed here")
		}
		if _, ok := value.(bool); key == service.WakeEnabledKey && !ok {
			return respondError(c, http.StatusBadRequest, "bt_wake_enabled must be true or false")
		}
		if key == service.StatusURLKey && !service.ValidStatusURL(value) {
			return respondError(c, http.StatusBadRequest, "the status update URL must start with http:// or https:// and have at most 255 characters")
		}
		if service.IsChannelKey(key) {
			return respondError(c, http.StatusBadRequest, "use PUT /api/devices/:id/ota/channel to change the firmware channel")
		}
	}
	// The frame password changes only through POST
	// /devices/:id/frame-password, which keeps the stored one in step. Here
	// the direct push below would change it on the frame behind the server's
	// back and lock the server out. Refused rather than dropped, before
	// anything is stored: a silently emptied edit would still advance the
	// sync timestamp.
	if _, ok := configMap["http_password"]; ok {
		return respondError(c, http.StatusBadRequest,
			"http_password cannot be set through the device config; use POST /api/devices/:id/frame-password")
	}

	var turned bool
	if configMap != nil {
		// A schedule's fields the edit leaves out keep the frame's values
		service.FillScheduleFields(configMap, device.DeviceConfig)
		// The dashboard used to offer 90 and 270; a frame refuses them, and
		// with them the whole push
		deg, ok := configMap["display_rotation_deg"]
		turned = ok && deg != 0.0 && deg != 180.0
		if turned {
			delete(configMap, "display_rotation_deg")
		}
		tokens := h.addDeviceToken(c, device, configMap)
		if h.updateStatusURL(c, device, configMap) || tokens || turned || configMap["rotate_schedules"] != nil {
			req.Config, _ = json.Marshal(configMap)
		}
	}

	// The dialog saves the frame's settings with every edit, including edits
	// that only concern the server (source, collage, calendar, ...). When
	// nothing the frame holds changed, there is nothing to store, and nothing
	// to push unless an earlier push of these same settings failed: trying an
	// asleep frame only makes the save wait for the timeout.
	// A refused angle in the edit may be stored too: replace that.
	unchanged := !turned && subsetOfStored(req.Config, device.DeviceConfig) &&
		subsetOfStored(req.ProcessingSettings, device.DeviceProcessingSettings) &&
		subsetOfStored(req.ColorPalette, device.DeviceColorPalette)
	canPush := device.Host != "" && configMap != nil
	// An edit whose schedule never arrived is retried too, though the rest did
	undelivered := device.ConfigUndelivered || device.ScheduleEditPending
	if unchanged && (!undelivered || !canPush) {
		return c.JSON(http.StatusOK, map[string]interface{}{
			"status":              "updated",
			"push_result":         "unchanged",
			"config_last_updated": device.ConfigLastUpdated,
		})
	}

	configLastUpdated := device.ConfigLastUpdated
	stored := [3]string{device.DeviceConfig, device.DeviceProcessingSettings, device.DeviceColorPalette}
	if !unchanged {
		// Every stored edit gets its own version, even two in one second, so
		// a frame reporting one never confirms the other.
		configLastUpdated = max(time.Now().Unix(), device.ConfigLastUpdated+1)
		// Pending from the moment it is stored, so an interrupted push
		// still leaves it to be retried.
		updates := map[string]interface{}{
			"config_last_updated":   configLastUpdated,
			"config_undelivered":    true,
			"schedule_edit_pending": false,
		}
		if len(req.Config) > 0 {
			updates["device_config"] = string(req.Config)
			stored[0] = string(req.Config)
		}
		if len(req.ProcessingSettings) > 0 {
			updates["device_processing_settings"] = string(req.ProcessingSettings)
			stored[1] = string(req.ProcessingSettings)
		}
		if len(req.ColorPalette) > 0 {
			updates["device_color_palette"] = string(req.ColorPalette)
			stored[2] = string(req.ColorPalette)
		}
		// The frame's schedules serve until the edit reaches it; pruned with
		// the store, so a save in between isn't pruned against this one
		_ = h.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&device).Updates(updates).Error; err != nil {
				return err
			}
			if len(req.Config) > 0 {
				pruneUntilDelivered(tx, device.ID, string(req.Config), device.FrameConfig)
			}
			return nil
		})
	}

	// Attempt to push directly to the device. Processing settings go FIRST:
	// the config push advances the device's sync timestamp, and a partial
	// failure after it would leave the settings undeliverable (the device
	// would report itself current on its next fetch and applyConfigSync
	// would skip the payload). When the processing push fails, the config
	// push is skipped too so the whole edit stays eligible for the deferred
	// sync path.
	//
	// Everything stored is pushed, not just what this save carried, so
	// anything still pending from an earlier failed push goes along and a
	// push the frame answers confirms all of it. Settings that could not be
	// pushed at all stay pending for the frame to pick up.
	pushConfig, pushProcessing := configMap, req.ProcessingSettings
	var all map[string]interface{}
	if json.Unmarshal([]byte(stored[0]), &all) == nil && all != nil {
		pushConfig = all
	}
	if p := strings.TrimSpace(stored[1]); p != "" && p != "{}" {
		pushProcessing = json.RawMessage(p)
	}
	pushResult := "synced"
	if !canPush {
		// Nothing to push
	} else if err := h.waker.EnsureAwake(c.Request().Context(), &device); err != nil {
		log.Printf("Could not push config to device %d: %v (will sync on next image fetch)", device.ID, err)
		pushResult = "offline"
	} else {
		pushResult = h.pushDeviceConfig(device, &configLastUpdated, stored, pushProcessing,
			storedPalette(stored[2]), pushConfig)
		if pushResult == "synced" {
			confirmDelivered(h.db, device.ID, device.Host, configLastUpdated, stored, 0)
		}
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":              "updated",
		"push_result":         pushResult,
		"config_last_updated": configLastUpdated,
	})
}

// pushDeviceConfig pushes an edit straight to the device and reports
// "synced", "offline" when it has to wait for the next image fetch, or
// "auth_required" when the frame refused the stored password: the edit still
// reaches the frame with its next image fetch (that channel is the frame's
// own, not password-gated), but the webapp should ask for the password.
func (h *ImageHandler) pushDeviceConfig(device model.Device, version *int64, stored [3]string,
	processingSettings, palette json.RawMessage, configMap map[string]interface{}) string {
	err := h.pushIfCurrent(device, version, stored, func(client *photoframe.Client) error {
		if len(processingSettings) > 0 {
			if err := client.PushProcessingSettings(processingSettings); err != nil {
				return err
			}
		}
		if len(palette) > 0 {
			if err := client.PushPalette(palette); err != nil {
				return err
			}
		}
		if err := client.PushConfig(service.ConfigForFrame(configMap)); err != nil {
			return err
		}
		h.followWakeSwitch(client, device, configMap)
		return nil
	})
	if err != nil {
		log.Printf("Could not push config to device %d: %v (will sync on next image fetch)", device.ID, err)
		return configPushFailure(err)
	}
	return "synced"
}

// followWakeSwitch reads how to wake a frame that was just told to turn
// Bluetooth wake on or off, so waking it is offered only while it works.
func (h *ImageHandler) followWakeSwitch(client *photoframe.Client, device model.Device, cfg map[string]interface{}) {
	on, ok := cfg[service.WakeEnabledKey].(bool)
	if !ok {
		return
	}
	// As it is now: another push may have changed it while this one waited
	host := device.Host
	if err := h.db.First(&device, device.ID).Error; err != nil || device.Host != host || on == (device.BTWakeMAC != "") {
		return
	}
	// The settings arrived: without an answer the target stays until the next read
	info, err := client.FetchSystemInfo()
	if err == nil && service.UpdateWakeTarget(&device, info) {
		err = service.StoreWakeTarget(h.db, &device)
	}
	if err != nil {
		log.Printf("Could not update how to wake device %d: %v", device.ID, err)
	}
}

// pushStored pushes the stored processing settings and palette, then cfg:
// the config push advances the frame's version, so it goes last.
func (h *ImageHandler) pushStored(client *photoframe.Client, device model.Device, cfg map[string]interface{}) error {
	if p := strings.TrimSpace(device.DeviceProcessingSettings); p != "" && p != "{}" {
		if err := client.PushProcessingSettings(json.RawMessage(p)); err != nil {
			return err
		}
	}
	if p := storedPalette(device.DeviceColorPalette); len(p) > 0 {
		if err := client.PushPalette(p); err != nil {
			return err
		}
	}
	if err := client.PushConfig(service.ConfigForFrame(cfg)); err != nil {
		return err
	}
	h.followWakeSwitch(client, device, cfg)
	return nil
}

// storedPalette is a stored palette to push, or nil for none.
func storedPalette(stored string) json.RawMessage {
	if p := strings.TrimSpace(stored); p != "" && p != "{}" {
		return json.RawMessage(p)
	}
	return nil
}

// errSuperseded: the config to push is no longer the stored one.
var errSuperseded = errors.New("a newer config was saved meanwhile")

// frameLock is held by a push to the frame, a pull from it and its own post.
func (h *ImageHandler) frameLock(id uint) *sync.Mutex {
	return service.FrameSyncLock(h.db, id)
}

// isStored reports whether stored (config, processing settings, palette) at
// version are the stored settings.
func (h *ImageHandler) isStored(id uint, version int64, stored [3]string) (bool, error) {
	var n int64
	err := h.db.Model(&model.Device{}).
		Where("id = ? AND config_last_updated = ? AND device_config = ? AND "+
			"device_processing_settings = ? AND device_color_palette = ?",
			id, version, stored[0], stored[1], stored[2]).
		Count(&n).Error
	return n > 0, err
}

// pushIfCurrent runs push against the frame while the settings in stored at
// version are still the stored ones, one push per frame at a time, so an
// older push can't land after a newer one. The frame client is taken at the device's host as
// loaded: if it changed meanwhile, the deferred sync delivers the edit.
// version is updated when the push failed and its edit was restamped.
func (h *ImageHandler) pushIfCurrent(device model.Device, version *int64, stored [3]string,
	push func(*photoframe.Client) error) error {
	mu := h.frameLock(device.ID)
	mu.Lock()
	defer mu.Unlock()
	if ok, err := h.isStored(device.ID, *version, stored); err != nil {
		return err
	} else if !ok {
		return errSuperseded
	}
	client, release, err := service.FrameClientAt(h.db, device.ID, device.Host)
	if err != nil {
		return err
	}
	defer release()
	// The frame's config is about to change: no snapshot is of a version it
	// will report, so a fetch meanwhile sends whole schedules
	h.db.Model(&model.Device{}).Where("id = ?", device.ID).Update("frame_config_version", 0)
	err = push(client)
	if err != nil {
		h.restampAfterPush(device.ID, version, stored[0])
	} else if ok, _ := h.isStored(device.ID, *version, stored); !ok {
		h.restampAfterPush(device.ID, version, stored[0])
	}
	return err
}

// restampAfterPush raises an undelivered stored edit's version to now, after
// a push that failed or was replaced: each of its requests stamped the frame
// with its clock, and the next fetch would take that stamp for an edit made
// on the frame and pull the frame's settings over the stored edit.
func (h *ImageHandler) restampAfterPush(id uint, version *int64, config string) {
	now := time.Now().Unix()
	res := h.db.Model(&model.Device{}).
		Where("id = ? AND config_last_updated = ? AND device_config = ? AND config_undelivered = ? AND "+
			"config_last_updated < ?", id, *version, config, true, now).
		Update("config_last_updated", now)
	if res.Error == nil && res.RowsAffected > 0 {
		*version = now
		return
	}
	h.db.Model(&model.Device{}).
		Where("id = ? AND config_undelivered = ? AND config_last_updated < ?", id, true, now).
		Update("config_last_updated", now)
}

// configPushFailure is the push_result for a failed direct push.
func configPushFailure(err error) string {
	var se *photoframe.StatusError
	if errors.As(err, &se) && se.StatusCode == http.StatusUnauthorized {
		return "auth_required"
	}
	return "offline"
}

// confirmDelivered clears the pending flag for exactly the settings a frame
// was found to hold: the stored version, the three stored copies, and the
// host it answered at. A save or host change stored meanwhile, even within
// the same second, keeps its own pending flag.
// frameTS is the config version the frame reported with it, 0 if unknown.
func confirmDelivered(db *gorm.DB, id uint, host string, version int64, stored [3]string, frameTS int64) {
	updates := map[string]interface{}{"config_undelivered": false}
	// What the frame now holds, unless the schedule stayed out
	if service.HasSchedules(stored[0]) {
		updates["frame_config"] = stored[0]
		updates["frame_config_version"] = frameTS
		// Its schedules arrived along
		updates["schedule_edit_pending"] = false
	}
	// The frame runs the stored schedules now; the bindings of its old ones go
	prune := ""
	if updates["frame_config"] != nil {
		prune = stored[0]
	}
	storeThenPrune(db, id, prune, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.Device{}).
			Where("id = ? AND host = ? AND config_last_updated = ? AND device_config = ? AND "+
				"device_processing_settings = ? AND device_color_palette = ?",
				id, host, version, stored[0], stored[1], stored[2]).
			Updates(updates)
	})
}

// storeThenPrune runs update and, if it changed the row, prunes for
// configRaw ("" for no pruning) in the same transaction, so a save stored
// in between isn't pruned against the older config.
func storeThenPrune(db *gorm.DB, deviceID uint, configRaw string, update func(tx *gorm.DB) *gorm.DB) (int64, error) {
	var rows int64
	err := db.Transaction(func(tx *gorm.DB) error {
		res := update(tx)
		if res.Error != nil {
			return res.Error
		}
		rows = res.RowsAffected
		if rows > 0 && configRaw != "" {
			pruneForFrame(tx, deviceID, configRaw)
		}
		return nil
	})
	return rows, err
}

// subsetOfStored reports whether every field of an edited settings object
// already holds the same value in the stored copy. The stored copy can hold
// more fields than an edit sends (it is pulled whole from the frame), so only
// the edit's own fields are compared. An empty edit changes nothing.
func subsetOfStored(edit json.RawMessage, stored string) bool {
	if len(edit) == 0 {
		return true
	}
	var e, s map[string]interface{}
	if json.Unmarshal(edit, &e) != nil || json.Unmarshal([]byte(stored), &s) != nil {
		return false
	}
	for k, v := range e {
		sv, ok := s[k]
		if !ok || !sameSetting(sv, v) {
			return false
		}
	}
	return true
}

// sameSetting compares two decoded JSON values. Numbers match within half a
// thousandth: the frame keeps floats as float32 and the dialog rounds what it
// shows to three decimals (0.899999976 comes back as 0.9), and no setting is
// edited at a finer step than that.
func sameSetting(a, b interface{}) bool {
	switch av := a.(type) {
	case float64:
		bv, ok := b.(float64)
		return ok && math.Abs(av-bv) <= 0.0005
	case map[string]interface{}:
		bv, ok := b.(map[string]interface{})
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			if w, ok := bv[k]; !ok || !sameSetting(v, w) {
				return false
			}
		}
		return true
	case []interface{}:
		bv, ok := b.([]interface{})
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !sameSetting(av[i], bv[i]) {
				return false
			}
		}
		return true
	default:
		return a == b
	}
}

// GetDeviceConfig returns the server-side device config.
// GET /api/devices/:id/config
func (h *ImageHandler) GetDeviceConfig(c echo.Context) error {
	id, _ := strconv.Atoi(c.Param("id"))

	var device model.Device
	if err := h.db.First(&device, uint(id)).Error; err != nil {
		return respondError(c, http.StatusNotFound, "device not found")
	}

	resp := map[string]interface{}{
		"config_last_updated": device.ConfigLastUpdated,
	}
	// Saving them again, unchanged, then retries the push
	if device.ConfigUndelivered || device.ScheduleEditPending {
		resp["undelivered"] = true
	}

	if device.DeviceConfig != "" && device.DeviceConfig != "{}" {
		shared := service.StripWakeConfig(device.DeviceConfig)
		resp["config"] = json.RawMessage(shared)
		// The dashboard may be at another address than the frame uses
		if userID, ok := c.Get("user_id").(uint); ok {
			resp["server_urls"] = service.ServerScheduleURLs(device.DeviceConfig, func(t string) bool {
				return h.auth.IsCurrentDeviceToken(t, userID, device.ID)
			})
		}
	}
	if device.DeviceProcessingSettings != "" && device.DeviceProcessingSettings != "{}" {
		resp["processing_settings"] = json.RawMessage(device.DeviceProcessingSettings)
	}
	if device.DeviceColorPalette != "" && device.DeviceColorPalette != "{}" {
		resp["color_palette"] = json.RawMessage(device.DeviceColorPalette)
	}

	return c.JSON(http.StatusOK, resp)
}

// buildConfigPayload builds the X-Config-Payload JSON from device's stored config.
// Returns empty string if there's nothing to send. For a format-2 frame the
// schedules carry only what differs from the frame's, and no rotate_cron.
// frameTS is the config version the frame reported: only a snapshot of that
// version can show what it already has.
func buildConfigPayload(device *model.Device, withoutSchedule, format2 bool, frameTS int64) string {
	payload := map[string]json.RawMessage{}

	if device.DeviceConfig != "" && device.DeviceConfig != "{}" {
		var cfg map[string]interface{}
		if err := json.Unmarshal([]byte(device.DeviceConfig), &cfg); err != nil {
			return ""
		}
		if withoutSchedule {
			cfg = service.WithoutSchedule(cfg)
		} else {
			cfg = service.ConfigForFrame(cfg)
			if list, ok := cfg["rotate_schedules"].([]interface{}); ok && format2 {
				delete(cfg, "rotate_cron")
				if changes, changed := service.ScheduleChanges(list, device.FrameConfig,
					device.FrameConfigVersion > 0 && device.FrameConfigVersion == frameTS); changed {
					cfg["rotate_schedules"] = changes
				} else {
					delete(cfg, "rotate_schedules")
				}
			}
		}
		raw, err := json.Marshal(cfg)
		if err != nil {
			return ""
		}
		payload["config"] = raw
	}
	if device.DeviceProcessingSettings != "" && device.DeviceProcessingSettings != "{}" {
		payload["processing_settings"] = json.RawMessage(device.DeviceProcessingSettings)
	}
	if device.DeviceColorPalette != "" && device.DeviceColorPalette != "{}" {
		payload["color_palette"] = json.RawMessage(device.DeviceColorPalette)
	}

	if len(payload) == 0 {
		return ""
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(data)
}

// maxDisplayDim bounds the display width and height a frame may ask for:
// rendering allocates for every pixel, and the largest panel is 1872 wide.
const maxDisplayDim = 4096

// isServedThumbnailID reports whether id has the form ServeImage gives a
// served thumbnail: decimal digits only.
func isServedThumbnailID(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (h *ImageHandler) GetServedImageThumbnail(c echo.Context) error {
	id := c.Param("id")
	// The ids ServeImage hands out are UnixNano timestamps. Anything else is
	// refused before it reaches a path: "x/../../<dir>/<name>" used to read
	// any .jpg on the host, and this route needs no login.
	if !isServedThumbnailID(id) {
		return respondError(c, http.StatusBadRequest, "invalid id")
	}

	thumbPath := filepath.Join(h.dataDir, fmt.Sprintf("thumb_%s.jpg", id))
	data, err := os.ReadFile(thumbPath)
	if err != nil {
		if os.IsNotExist(err) {
			return respondError(c, http.StatusNotFound, "thumbnail not found")
		}
		return respondError(c, http.StatusInternalServerError, "failed to read thumbnail")
	}

	// Delete after 5 minutes instead of immediately
	go func() {
		time.Sleep(5 * time.Minute)
		os.Remove(thumbPath)
	}()

	// Set Content-Length header
	c.Response().Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))

	return c.Blob(http.StatusOK, "image/jpeg", data)
}

// postRotateWaitSec is how long we ask a device to stay awake after rotating so
// we can pull its config. The firmware clamps this to its own maximum.
const postRotateWaitSec = 20

// applyConfigSync reconciles config between server and device on each image
// fetch, using the device's reported X-Config-Last-Updated timestamp:
//   - server newer → push our config down via X-Config-Payload (device applies it)
//   - device newer → ask the device to stay up (X-Post-Rotate-Wait-Sec) and pull
//     its config in the background, catching the server up to on-device edits
//
// Shared by the bypass branch and the main flow.
func (h *ImageHandler) applyConfigSync(c echo.Context, loaded *model.Device, deviceFound bool) {
	if !deviceFound {
		return
	}
	// The row as it is now: a save, and its push, may have landed while the
	// picture was rendered
	device := loaded
	var fresh model.Device
	if h.db.First(&fresh, loaded.ID).Error == nil {
		device = &fresh
	}

	deviceConfigTS := int64(0)
	if tsStr := c.Request().Header.Get("X-Config-Last-Updated"); tsStr != "" {
		if ts, err := strconv.ParseInt(tsStr, 10, 64); err == nil {
			deviceConfigTS = ts
		}
	}

	h.offerStatusURL(c, device, deviceConfigTS)

	serverNewer := device.ConfigLastUpdated > 0 && device.ConfigLastUpdated > deviceConfigTS

	// Firmware with rotate_schedules while the stored config has none: the
	// stored schedule is in a form it refuses from here.
	format, _ := strconv.Atoi(c.Request().Header.Get("X-Config-Format"))
	if format >= service.ScheduleConfigFormat && !service.HasSchedules(device.DeviceConfig) {
		// The edit's schedule waits for a pull whatever the frame's timestamp
		// says once the rest of it was sent, which advances that timestamp
		keepEdit := serverNewer || device.ScheduleEditPending
		if serverNewer {
			if !device.ScheduleEditPending {
				h.db.Model(&model.Device{}).
					Where("id = ? AND config_last_updated = ? AND device_config = ?",
						device.ID, device.ConfigLastUpdated, device.DeviceConfig).
					Update("schedule_edit_pending", true)
			}
			// Everything but the schedule, which only a pull can move over
			if payload := buildConfigPayload(device, true, true, deviceConfigTS); len(payload) > maxConfigPayload {
				log.Printf("Config sync: device %d: config payload of %d bytes is over the frame's %d, not sent",
					device.ID, len(payload), maxConfigPayload)
			} else if payload != "" {
				c.Response().Header().Set("X-Config-Payload", payload)
			}
		} else if device.ConfigUndelivered && deviceConfigTS > 0 {
			// It has what was sent; the stored schedule stays as it is
			log.Printf("Config sync: device %d has the config but for its schedule, kept in the older form", device.ID)
			confirmDelivered(h.db, device.ID, device.Host, device.ConfigLastUpdated,
				[3]string{device.DeviceConfig, device.DeviceProcessingSettings, device.DeviceColorPalette}, deviceConfigTS)
		}
		if device.Host != "" && h.mayPull(device.ID) {
			c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
			h.pullDeviceConfigAsync(*device, deviceConfigTS, keepEdit)
		}
		return
	}

	// A schedule edit too large for the payload waits to be pushed, over
	// whatever the frame's timestamp says
	format2 := format >= service.ScheduleConfigFormat
	pending := format2 && device.ScheduleEditPending

	// Device has edits we haven't captured: ask it to stay up and pull them.
	if deviceConfigTS > device.ConfigLastUpdated && !pending {
		if device.Host == "" {
			return // remote device we can't reach back to
		}
		c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
		h.pullDeviceConfigAsync(*device, deviceConfigTS, false)
		return
	}
	// A schedule still waits, and the frame has edits since the rest of its
	// edit: the frame's settings are kept, the schedules moved onto them
	if pending && deviceConfigTS > device.ConfigLastUpdated && device.Host != "" {
		if h.mayPull(device.ID) {
			c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
			h.pullDeviceConfigAsync(*device, deviceConfigTS, true)
		}
		return
	}

	// A frame stamped in the second of an undelivered edit may have stamped
	// it applying part of a failed push: the edit is sent again
	tie := device.ConfigUndelivered && device.Host != "" && deviceConfigTS == device.ConfigLastUpdated

	// Server has newer config: push it down. (Nothing to push if we've never
	// recorded a server-side edit, or the device is already current.)
	if !pending && !tie && (device.ConfigLastUpdated <= 0 || device.ConfigLastUpdated <= deviceConfigTS) {
		if device.ConfigUndelivered && deviceConfigTS > 0 {
			// The frame reports the stored settings: they reached it after
			// all. Unless an edit stored meanwhile is newer than what it has.
			confirmDelivered(h.db, device.ID, device.Host, device.ConfigLastUpdated,
				[3]string{device.DeviceConfig, device.DeviceProcessingSettings, device.DeviceColorPalette}, deviceConfigTS)
		} else if !device.ConfigUndelivered && lacksStatusURL(c, device) && device.Host != "" && h.mayPull(device.ID) {
			// Updated since its config was read: read again, for its next
			// image to come with the address
			c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
			h.pullDeviceConfigAsync(*device, deviceConfigTS, false)
		}
		return
	}
	payload := buildConfigPayload(device, false, format2, deviceConfigTS)
	if format2 && len(payload) > maxConfigPayload {
		// The rest now; the schedules stay pending, pushed directly
		log.Printf("Config sync: device %d: config payload of %d bytes is over the frame's %d; "+
			"sending it without rotate_schedules", device.ID, len(payload), maxConfigPayload)
		h.setScheduleEditPending(device, true)
		if payload = buildConfigPayload(device, true, true, deviceConfigTS); len(payload) > maxConfigPayload {
			log.Printf("Config sync: device %d: config payload still %d bytes without its schedules, not sent",
				device.ID, len(payload))
			payload = ""
		}
		if device.Host != "" && h.mayPull(device.ID) {
			c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
			h.pushConfigAsync(*device)
		}
	} else if pending {
		h.setScheduleEditPending(device, false)
	}
	if payload == "" {
		return
	}
	c.Response().Header().Set("X-Config-Payload", payload)
	log.Printf("Config sync: pushing config to device (server=%d, device=%d)",
		device.ConfigLastUpdated, deviceConfigTS)
}

// maxConfigPayload is the largest X-Config-Payload value a format-2 frame
// takes: its HTTP header receive buffer.
const maxConfigPayload = 8191

// setScheduleEditPending flags the stored edit's schedule as not delivered
// (or delivered), unless another edit was stored meanwhile.
func (h *ImageHandler) setScheduleEditPending(device *model.Device, pending bool) {
	if device.ScheduleEditPending == pending {
		return
	}
	h.db.Model(&model.Device{}).
		Where("id = ? AND config_last_updated = ? AND device_config = ?",
			device.ID, device.ConfigLastUpdated, device.DeviceConfig).
		Update("schedule_edit_pending", pending)
}

// Frames behind NAT may never be reachable. Limit discovery to the same
// interval as a failed config pull, independently of any pending user edit.
func (h *ImageHandler) mayProbeChannel(id uint, now time.Time) bool {
	h.pullsMu.Lock()
	defer h.pullsMu.Unlock()
	if now.Sub(h.otaProbes[id]) < pullRetry {
		return false
	}
	if h.otaProbes == nil {
		h.otaProbes = map[uint]time.Time{}
	}
	h.otaProbes[id] = now
	return true
}

// The frame starts its HTTP server after transferring and displaying the
// picture. Allow for a slow panel without asking the frame to stay up longer.
const channelRetryWindow = 90*time.Second + postRotateWaitSec*time.Second

type channelTarget struct {
	id   uint
	host string
}

// Each image response opens another full window, even if a worker is
// still retrying the previous one.
func (h *ImageHandler) extendChannelWindow(target channelTarget, now time.Time) bool {
	_, running := h.otaDeliveries.Swap(target, now.Add(channelRetryWindow))
	return !running
}

func (h *ImageHandler) deliverChannel(id uint, host string) {
	target := channelTarget{id, host}
	if !h.extendChannelWindow(target, time.Now()) {
		return
	}
	go func() {
		for {
			deadline, _ := h.otaDeliveries.Load(target)
			if time.Now().Before(deadline.(time.Time)) {
				result, err := service.FrameOTAChannel(h.db, id, service.OTARequest{Host: host, Wake: true})
				if err == nil && (result.Pending != "" || result.DeviceID == "" || result.Channel == "") && (result.State == "offline" || result.State == "busy") {
					time.Sleep(2 * time.Second)
					continue
				}
			}
			if h.otaDeliveries.CompareAndDelete(target, deadline) {
				return
			}
		}
	}()
}

// pushWithoutImage delivers a stored edit the frame lacks when there is no
// picture to carry it, such as one moving the frame off a source removed
// meanwhile: the frame stays up for a direct push, even after a refusal.
func (h *ImageHandler) pushWithoutImage(c echo.Context, device model.Device) {
	ts, _ := strconv.ParseInt(c.Request().Header.Get("X-Config-Last-Updated"), 10, 64)
	format, _ := strconv.Atoi(c.Request().Header.Get("X-Config-Format"))
	// (an undelivered edit in the second of the frame's stamp too, as with a
	// picture)
	newer := device.ConfigLastUpdated > ts || device.ScheduleEditPending ||
		(device.ConfigUndelivered && device.ConfigLastUpdated == ts)
	// An edit in the older form is moved over by a pull first
	movable := format < service.ScheduleConfigFormat || service.HasSchedules(device.DeviceConfig)
	if !newer || device.Host == "" || !h.mayPull(device.ID) {
		return
	}
	c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
	// That, or a pending schedule on a frame with edits since: only the
	// schedules move onto the frame's settings, as with a picture
	if !movable || device.ScheduleEditPending && ts > device.ConfigLastUpdated {
		h.pullDeviceConfigAsync(device, ts, true)
		return
	}
	h.pushConfigAsync(device)
}

// pushConfigAsync pushes the stored config straight to a frame that stays
// up after this fetch, for a schedule edit too large for the payload.
func (h *ImageHandler) pushConfigAsync(device model.Device) {
	var cfg map[string]interface{}
	if json.Unmarshal([]byte(device.DeviceConfig), &cfg) != nil {
		return
	}
	stored := [3]string{device.DeviceConfig, device.DeviceProcessingSettings, device.DeviceColorPalette}
	go func() {
		deadline := time.Now().Add(postRotateWaitSec * time.Second)
		version := device.ConfigLastUpdated
		for {
			err := h.pushIfCurrent(device, &version, stored,
				func(client *photoframe.Client) error { return h.pushStored(client, device, cfg) })
			if errors.Is(err, errSuperseded) {
				log.Printf("Config sync: device %d was saved meanwhile; not pushing the older config", device.ID)
				return
			}
			if err == nil {
				h.db.Model(&model.Device{}).
					Where("id = ? AND config_last_updated = ? AND device_config = ?",
						device.ID, version, device.DeviceConfig).
					Update("schedule_edit_pending", false)
				confirmDelivered(h.db, device.ID, device.Host, version, stored, 0)
				h.pullDone(device.ID)
				log.Printf("Config sync: pushed device %d its schedules", device.ID)
				return
			}
			if service.IsFrameAuthError(err) || time.Now().After(deadline) {
				log.Printf("Config sync: could not push device %d its schedules: %v", device.ID, err)
				return
			}
			time.Sleep(2 * time.Second)
		}
	}()
}

// pullDeviceConfigAsync fetches the device's current config in the background and
// stores it, catching the server up when config was changed on the device. The
// device keeps its HTTP server up for postRotateWaitSec after rotating (it saw
// X-Post-Rotate-Wait-Sec), so we retry within that window until it answers.
// With keepEdit, the stored config is an edit the frame hasn't had: it stays,
// moved onto the frame's rotate_schedules, and is pushed (migrateEdit).
func (h *ImageHandler) pullDeviceConfigAsync(device model.Device, deviceTS int64, keepEdit bool) {
	if device.Host == "" || !h.startPull(device.ID) {
		return
	}
	go func() {
		defer h.endPull(device.ID)
		deadline := time.Now().Add(postRotateWaitSec * time.Second)
		for {
			done, err := h.pullOnce(device, deviceTS, keepEdit)
			if done {
				return
			}
			// A rejected password stays rejected, and every retry would spend
			// another of the frame's free wrong guesses.
			if service.IsFrameAuthError(err) {
				log.Printf("Config sync: device %s refused the stored password, not pulling its config: %v",
					device.Host, err)
				return
			}
			if time.Now().After(deadline) {
				log.Printf("Config sync: could not reach device %s to pull config within %ds",
					device.Host, postRotateWaitSec)
				return
			}
			time.Sleep(2 * time.Second)
		}
	}()
}

// startPull reports whether no pull is running for the frame, and marks one:
// fetches come in faster than a stalled frame answers.
func (h *ImageHandler) startPull(id uint) bool {
	h.pullsMu.Lock()
	defer h.pullsMu.Unlock()
	if h.pulling[id] {
		return false
	}
	if h.pulling == nil {
		h.pulling = map[uint]bool{}
	}
	h.pulling[id] = true
	return true
}

func (h *ImageHandler) endPull(id uint) {
	h.pullsMu.Lock()
	delete(h.pulling, id)
	h.pullsMu.Unlock()
}

// frameSettings is what a pull read from the frame.
type frameSettings struct {
	config, processing, palette string
}

// pullOnce is one try of pullDeviceConfigAsync, done when it got through.
// It holds the frame's lock, so it reads no frame halfway through a push nor
// stores before a failed one restamps.
func (h *ImageHandler) pullOnce(device model.Device, deviceTS int64, keepEdit bool) (bool, error) {
	mu := h.frameLock(device.ID)
	mu.Lock()
	locked := true
	defer func() {
		if locked {
			mu.Unlock()
		}
	}()
	// A client per attempt, with the password stored at that moment: the
	// frame's password may be changed while the pull waits. The host stays
	// the one that asked, whose timestamp this pull is for.
	client, release, cerr := service.FrameClientAt(h.db, device.ID, device.Host)
	if cerr != nil {
		log.Printf("Config sync: not pulling config for device %d: %v", device.ID, cerr)
		return true, cerr
	}
	released := false
	defer func() {
		if !released {
			release()
		}
	}()
	// Within the window the frame stays up for, not the client's two minutes
	client = client.WithTimeout(postRotateWaitSec * time.Second)
	var got frameSettings
	var err error
	if got.config, err = client.FetchConfig(); err != nil {
		return false, err
	}
	// Cache the wake target under the host lock, even if the rest of the pull
	// fails. Turning wake on or off is what may have led to it.
	sysInfo, serr := client.FetchSystemInfo()
	if serr != nil {
		sysInfo = nil
	}
	service.RememberFrameID(h.db, device.ID, device.Host, sysInfo)
	if service.UpdateWakeTarget(&device, sysInfo) {
		if err := service.StoreWakeTarget(h.db, &device); err != nil {
			return false, err
		}
	}
	got.config = service.StripWakeConfig(got.config)
	// Only the stored schedules move onto a frame newer than the stored edit:
	// it had the rest, and may have edits of its own since
	frameNewer := deviceTS > device.ConfigLastUpdated
	if !keepEdit || frameNewer {
		// All of it, or another try: a part missing would be taken as pulled
		if got.processing, err = client.FetchProcessingSettings(); err != nil {
			return false, err
		}
		if got.palette, err = client.FetchPalette(); err != nil {
			return false, err
		}
	}
	if keepEdit {
		// Both holds go first: the push below takes them again, and a
		// password change queued meanwhile would wait on this one forever
		released, locked = true, false
		release()
		mu.Unlock()
		h.migrateEdit(device, got, deviceTS, frameNewer)
		return true, nil
	}
	updates := map[string]interface{}{
		"device_config":              got.config,
		"frame_config":               got.config,
		"frame_config_version":       deviceTS,
		"config_last_updated":        deviceTS,
		"device_processing_settings": got.processing,
		"device_color_palette":       got.palette,
		"config_undelivered":         false,
	}
	if service.StatusURLFilled(got.config) {
		updates["status_url_filled"] = true
	}
	var parsed struct {
		DisplayOrientation string `json:"display_orientation"`
	}
	if json.Unmarshal([]byte(got.config), &parsed) == nil && parsed.DisplayOrientation != "" {
		updates["orientation"] = parsed.DisplayOrientation
	}
	// Not over a save made while this pull waited for the frame
	rows, serr := storeThenPrune(h.db, device.ID, got.config, func(tx *gorm.DB) *gorm.DB {
		return tx.Model(&model.Device{}).
			Where("id = ? AND config_last_updated = ? AND device_config = ?",
				device.ID, device.ConfigLastUpdated, device.DeviceConfig).
			Updates(updates)
	})
	switch {
	case serr != nil:
		log.Printf("Config sync: failed to store pulled config for device %d: %v", device.ID, serr)
	case rows == 0:
		log.Printf("Config sync: device %d was saved meanwhile; not storing its pulled config", device.ID)
	default:
		log.Printf("Config sync: pulled newer config from device %s (ts=%d)", device.Host, deviceTS)
		// Read for its status_url alone and still without: not again soon
		_, known := service.StatusURLOf(got.config)
		if known || deviceTS != device.ConfigLastUpdated || !service.HasSchedules(device.DeviceConfig) {
			h.pullDone(device.ID)
		}
	}
	return true, nil
}

// rotate90CW returns src rotated 90° clockwise. Used for bypass sources to
// translate from the device's logical (oriented) layout to the panel's
// native physical layout.
func rotate90CW(src image.Image) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, sh, sw))
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			dst.Set(sh-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// serverImageURL reports whether raw is an image URL of this server, as
// "Use this server" builds it: /image or /image/<source> under the configured
// device-facing base URL, or, without one, on the host the dashboard was
// opened at (the browser's Origin, or the request's Host).
func (h *ImageHandler) serverImageURL(c echo.Context, raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	base := ""
	if h.settings != nil {
		base, _ = h.settings.Get("device_image_base_url")
	}
	if base = strings.TrimRight(strings.TrimSpace(base), "/"); base != "" {
		b, err := url.Parse(base)
		if err != nil || !strings.EqualFold(u.Scheme, b.Scheme) || !strings.EqualFold(u.Hostname(), b.Hostname()) ||
			effectivePort(u) != effectivePort(b) {
			return false
		}
		rest, ok := strings.CutPrefix(u.Path, b.Path)
		return ok && isImagePath(rest)
	}
	if !isImagePath(u.Path) {
		return false
	}
	hosts := []string{hostOnly(c.Request().Host)}
	if o, err := url.Parse(c.Request().Header.Get("Origin")); err == nil && o.Host != "" {
		hosts = append(hosts, o.Hostname())
	}
	for _, host := range hosts {
		if host != "" && strings.EqualFold(host, u.Hostname()) {
			return true
		}
	}
	return false
}

// effectivePort is the URL's port, the scheme's default when it names none.
func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// isImagePath reports whether path is "/image" or "/image/<source>".
func isImagePath(path string) bool {
	if path == "/image" {
		return true
	}
	rest, ok := strings.CutPrefix(path, "/image/")
	return ok && rest != "" && !strings.Contains(rest, "/")
}

// hostOnly is the host of a Host header, without its port.
func hostOnly(hostport string) string {
	if u, err := url.Parse("//" + hostport); err == nil {
		return u.Hostname()
	}
	return ""
}

// addDeviceToken gives the URLs of an edit that point at this server the
// frame's device token: each such schedule (managed by this server, so it
// can keep sending settings), or else the legacy image_url. It reports
// whether it changed the edit.
func (h *ImageHandler) addDeviceToken(c echo.Context, device model.Device, cfg map[string]interface{}) bool {
	var targets, others []map[string]interface{}
	if list, ok := cfg["rotate_schedules"].([]interface{}); ok {
		for _, item := range list {
			if s, ok := item.(map[string]interface{}); ok {
				if u, _ := s["url"].(string); s["source"] == "url" && h.serverImageURL(c, u) {
					targets = append(targets, s)
				} else {
					others = append(others, s)
				}
			}
		}
	} else if u, ok := cfg["image_url"].(string); ok && h.serverImageURL(c, u) {
		targets = append(targets, cfg)
	}
	userID, ok := c.Get("user_id").(uint)
	if !ok {
		return false
	}
	// A schedule moved off this server loses its token and management; one
	// whose URL is as stored, or already serves this frame from here, hasn't
	// (the dashboard may be at another address than the frames use)
	stored := service.ScheduleURLs(device.DeviceConfig)
	known := map[string]bool{}
	for _, u := range service.ServerScheduleURLs(device.DeviceConfig, func(t string) bool {
		return h.auth.IsCurrentDeviceToken(t, userID, device.ID)
	}) {
		known[u] = true
	}
	changed := false
	for _, s := range others {
		id, _ := s["id"].(string)
		u, _ := s["url"].(string)
		if was, ok := stored[id]; (ok && strings.TrimSpace(u) == was) || known[strings.TrimSpace(u)] {
			continue
		}
		if t, _ := s["access_token"].(string); t != "" && h.auth.IsCurrentDeviceToken(t, userID, device.ID) {
			s["access_token"] = ""
			s["manage_config"] = false
			changed = true
		}
	}
	if len(targets) == 0 {
		return changed
	}
	username, _ := c.Get("username").(string)
	// Keep the token the frame already holds while it is valid: a freshly
	// signed one differs on every save, which would make every save look like
	// a change to the frame's settings.
	token := ""
	for _, t := range storedTokens(device.DeviceConfig) {
		if h.auth.IsCurrentDeviceToken(t, userID, device.ID) {
			token = t
			break
		}
	}
	if token == "" {
		var err error
		if token, err = h.auth.GetOrGenerateDeviceToken(userID, username, device.Name, &device.ID); err != nil {
			return changed
		}
	}
	for _, t := range targets {
		t["access_token"] = token
		if _, legacy := t["image_url"]; !legacy {
			t["manage_config"] = true
		}
	}
	return true
}

// storedTokens are the access tokens of a stored config: its schedules' and
// the legacy device-wide one.
func storedTokens(configRaw string) []string {
	var cfg struct {
		AccessToken string `json:"access_token"`
		Schedules   []struct {
			AccessToken string `json:"access_token"`
		} `json:"rotate_schedules"`
	}
	_ = json.Unmarshal([]byte(configRaw), &cfg)
	var out []string
	for _, s := range cfg.Schedules {
		if s.AccessToken != "" {
			out = append(out, s.AccessToken)
		}
	}
	if cfg.AccessToken != "" {
		out = append(out, cfg.AccessToken)
	}
	return out
}

// pruneScheduleBindings drops the bindings the stored config has no use for; a failure only leaves them inert.
func pruneScheduleBindings(db *gorm.DB, deviceID uint, configRaw string, alsoKeep ...string) {
	if err := service.PruneScheduleBindings(db, deviceID, configRaw, alsoKeep...); err != nil {
		log.Printf("device %d: pruning schedule bindings: %v", deviceID, err)
	}
}

// pruneUntilDelivered prunes for a stored config the frame hasn't had yet:
// what the frame's last known config serves stays, and with none known,
// everything stays. confirmDelivered prunes the rest.
func pruneUntilDelivered(db *gorm.DB, deviceID uint, configRaw, frameConfig string) {
	if service.HasSchedules(frameConfig) {
		pruneScheduleBindings(db, deviceID, configRaw, frameConfig)
	}
}

// pruneForFrame prunes for the config the frame runs, its own source too.
func pruneForFrame(db *gorm.DB, deviceID uint, configRaw string) {
	if err := service.PruneForFrameConfig(db, deviceID, configRaw); err != nil {
		log.Printf("device %d: pruning schedule bindings: %v", deviceID, err)
	}
}

// migrateEdit moves a stored edit in the older schedule form onto the
// frame's rotate_schedules, stores it and pushes it to the frame, which is
// awake to be pulled from. On a frame newer than the stored edit, only the
// edit's schedules move: onto the frame's settings, read into got.
func (h *ImageHandler) migrateEdit(device model.Device, got frameSettings, frameTS int64, frameNewer bool) {
	frameConfig := got.config
	base := device.DeviceConfig
	if frameNewer {
		onto, err := service.ScheduleOnto(device.DeviceConfig, frameConfig)
		if err != nil {
			log.Printf("Config sync: device %d: keeping the stored schedules: %v", device.ID, err)
			return
		}
		base = onto
		device.DeviceProcessingSettings, device.DeviceColorPalette = got.processing, got.palette
	}
	migrated := base
	var err error
	if !service.HasSchedules(base) {
		if migrated, err = service.MigrateConfig(base, frameConfig, service.NewScheduleID); err != nil {
			log.Printf("Config sync: device %d: migrating the stored config: %v", device.ID, err)
			return
		}
	}
	// A version of its own, newer than the frame's, so a failed push below
	// is sent with its next fetch
	version := max(time.Now().Unix(), device.ConfigLastUpdated+1, frameTS+1)
	// Only onto the edit it was made from: a save meanwhile is newer. Pruned
	// with the store, so a save in between isn't pruned against it
	var rows int64
	err = h.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.Device{}).
			Where("id = ? AND config_last_updated = ? AND device_config = ?",
				device.ID, device.ConfigLastUpdated, device.DeviceConfig).
			Updates(map[string]interface{}{"device_config": migrated, "config_last_updated": version,
				"config_undelivered": true, "schedule_edit_pending": false, "frame_config": frameConfig,
				"frame_config_version": frameTS, "device_processing_settings": device.DeviceProcessingSettings,
				"device_color_palette": device.DeviceColorPalette})
		if res.Error != nil {
			return res.Error
		}
		if rows = res.RowsAffected; rows > 0 {
			pruneUntilDelivered(tx, device.ID, migrated, frameConfig)
		}
		return nil
	})
	if err != nil || rows == 0 {
		return
	}
	h.pullDone(device.ID)
	var cfg map[string]interface{}
	if json.Unmarshal([]byte(migrated), &cfg) != nil {
		return
	}
	stored := [3]string{migrated, device.DeviceProcessingSettings, device.DeviceColorPalette}
	err = h.pushIfCurrent(device, &version, stored, func(client *photoframe.Client) error {
		return h.pushStored(client, device, cfg)
	})
	if err != nil {
		log.Printf("Config sync: device %d: pushing the migrated config: %v", device.ID, err)
		return
	}
	confirmDelivered(h.db, device.ID, device.Host, version, stored, 0)
	log.Printf("Config sync: moved device %d's schedule onto rotate_schedules", device.ID)
}

// pullRetry is how long a frame whose schedules could not be pulled is left
// alone before it is kept awake for another try.
const pullRetry = 3 * time.Hour

// mayPull says whether to keep the frame awake for a pull of its schedules:
// not again within pullRetry of a try that hasn't succeeded.
func (h *ImageHandler) mayPull(deviceID uint) bool {
	h.pullsMu.Lock()
	defer h.pullsMu.Unlock()
	if at, ok := h.pulls[deviceID]; ok && time.Since(at) < pullRetry {
		return false
	}
	if h.pulls == nil {
		h.pulls = map[uint]time.Time{}
	}
	h.pulls[deviceID] = time.Now()
	return true
}

// pullDone forgets a frame's pull tries once its config was stored.
func (h *ImageHandler) pullDone(deviceID uint) {
	h.pullsMu.Lock()
	delete(h.pulls, deviceID)
	h.pullsMu.Unlock()
}
