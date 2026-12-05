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
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	DB          *gorm.DB
	DataDir     string
}

type ImageHandler struct {
	settings    *service.SettingsService
	renderer    *service.RendererService
	processor   *service.ProcessorService
	connections *service.ConnectionManager
	sources     *imagesource.Registry
	weather     *weather.Client
	auth        *service.AuthService
	db          *gorm.DB
	dataDir     string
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
		db:          deps.DB,
		dataDir:     deps.DataDir,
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

	// Record what the frame reports with each fetch (battery level and
	// firmware version), so the dashboard can show the last known state
	// even while the frame sleeps.
	if deviceFound {
		updates := map[string]interface{}{}
		if batt, err := strconv.Atoi(c.Request().Header.Get("X-Battery-Percentage")); err == nil &&
			batt >= 0 && batt <= 100 {
			updates["battery_level"] = batt
			updates["battery_reported_at"] = time.Now()
		}
		if fw := c.Request().Header.Get("X-Firmware-Version"); fw != "" && len(fw) <= 32 {
			updates["firmware_version"] = fw
		}
		// The display type is otherwise only read when the device is added or
		// refreshed from hardware, and stays unknown if it was unreachable then
		if dt := model.KnownDisplayType(c.Request().Header.Get("X-Display-Type")); dt != "" && dt != device.DisplayType {
			updates["display_type"] = dt
			device.DisplayType = dt
		}
		if len(updates) > 0 {
			if uerr := h.db.Model(&model.Device{}).Where("id = ?", device.ID).Updates(updates).Error; uerr != nil {
				log.Printf("Failed to store reported state for device %d: %v", device.ID, uerr)
			}
		}
	}

	// The image source is ALWAYS the device's server-side assignment. The
	// /image/<source> path param is deliberately IGNORED so a device can never
	// be served a source that isn't assigned to it. (Legacy /image/<source>
	// URLs still route here for older firmware — the param is simply ignored.)
	// A device with no source set gets a 400 until it's configured server-side.
	source := ""
	if deviceFound {
		source = device.Source
	}
	if source == "" {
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
		if strings.Contains(err.Error(), "invalid source filter") {
			return respondError(c, http.StatusNotFound, "invalid source")
		}
		if errors.Is(err, gorm.ErrRecordNotFound) || strings.Contains(err.Error(), "record not found") {
			return respondError(c, http.StatusNotFound, "no photos found for this device")
		}
		return respondError(c, http.StatusInternalServerError, "failed to fetch photo: "+err.Error())
	}
	img = sourceResp.Image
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

		h.applyConfigSync(c, &device, deviceFound)

		c.Response().Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
		return c.Blob(http.StatusOK, "image/png", body)
	}

	// 1.6. Record History
	if deviceFound && len(servedImageIDs) > 0 {
		go func(devID uint, imgIDs []uint) {
			rows := make([]model.DeviceHistory, 0, len(imgIDs))
			now := time.Now()
			for _, imgID := range imgIDs {
				if imgID == 0 {
					continue
				}
				rows = append(rows, model.DeviceHistory{
					DeviceID: devID,
					ImageID:  imgID,
					ServedAt: now,
				})
			}
			if len(rows) == 0 {
				return
			}
			// Insert + prune in a single transaction so we acquire the
			// SQLite write lock once instead of three times. The prune
			// finds the served_at of the 51st-newest row and range-deletes
			// anything older; both halves hit the
			// idx_device_histories_device_served composite index, so this
			// stays O(log n) instead of the O(n) scan the previous
			// "NOT IN (subquery)" form degraded into.
			h.db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Create(&rows).Error; err != nil {
					return err
				}
				var cutoffs []time.Time
				if err := tx.Model(&model.DeviceHistory{}).
					Where("device_id = ?", devID).
					Order("served_at desc").
					Offset(50).
					Limit(1).
					Pluck("served_at", &cutoffs).Error; err != nil || len(cutoffs) == 0 {
					return nil
				}
				return tx.Where("device_id = ? AND served_at < ?", devID, cutoffs[0]).
					Delete(&model.DeviceHistory{}).Error
			})
		}(device.ID, servedImageIDs)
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
		imgWithOverlay = img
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

	// Determine output format based on firmware version (epdgz requires >= 2.6.1).
	// A panel that dithers on-device gets PNG from MapProcessingSettings below.
	firmwareVersion := c.Request().Header.Get("X-Firmware-Version")
	if firmwareVersion == "" || !photoframe.SupportsEPDGZ(firmwareVersion) {
		procOptions["format"] = "png"
	}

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
	pngOutput := procOptions["format"] == "png"

	log.Println("Processing image with options: ", procOptions)
	processedBytes, thumbBytes, err := h.processor.ProcessImage(imgWithOverlay, procOptions)
	if err != nil {
		fmt.Printf("Processor failed: %v\n", err)
		return respondError(c, http.StatusInternalServerError, "processor service failed: "+err.Error())
	}

	// 4. Cache Thumbnail & Set Headers
	if thumbBytes != nil {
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

	contentType := "application/octet-stream"
	if pngOutput {
		contentType = "image/png"
	}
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

	// Store device's config in database
	updates := map[string]interface{}{}
	if len(req.Config) > 0 {
		updates["device_config"] = string(req.Config)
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

	if len(updates) > 0 {
		h.db.Model(&device).Updates(updates)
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

	// If image_url points to this server, ensure a device token is included
	if configMap != nil {
		// Matches the unified bare "/image", the legacy "/image/<source>",
		// and any "/image?..." query form.
		if imageURL, ok := configMap["image_url"].(string); ok &&
			(strings.Contains(imageURL, "/image/") ||
				strings.HasSuffix(imageURL, "/image") ||
				strings.Contains(imageURL, "/image?")) {
			// Generate or reuse a device token
			if userID, ok := c.Get("user_id").(uint); ok {
				username, _ := c.Get("username").(string)
				// Keep the token the frame already holds while it is valid:
				// a freshly signed one differs on every save, which would
				// make every save look like a change to the frame's settings.
				var stored struct {
					AccessToken string `json:"access_token"`
				}
				_ = json.Unmarshal([]byte(device.DeviceConfig), &stored)
				token, err := stored.AccessToken, error(nil)
				if !h.auth.IsCurrentDeviceToken(token, userID, device.ID) {
					token, err = h.auth.GetOrGenerateDeviceToken(userID, username, device.Name, &device.ID)
				}
				if err == nil {
					configMap["access_token"] = token
					// Re-serialize with token for DB storage
					req.Config, _ = json.Marshal(configMap)
				}
			}
		}
	}

	// The dialog saves the frame's settings with every edit, including edits
	// that only concern the server (source, collage, calendar, ...). When
	// nothing the frame holds changed, there is nothing to store, and nothing
	// to push unless an earlier push of these same settings failed: trying an
	// asleep frame only makes the save wait for the timeout.
	unchanged := subsetOfStored(req.Config, device.DeviceConfig) &&
		subsetOfStored(req.ProcessingSettings, device.DeviceProcessingSettings) &&
		subsetOfStored(req.ColorPalette, device.DeviceColorPalette)
	canPush := device.Host != "" && configMap != nil
	if unchanged && (!device.ConfigUndelivered || !canPush) {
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
			"config_last_updated": configLastUpdated,
			"config_undelivered":  true,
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
		h.db.Model(&device).Updates(updates)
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
	if canPush {
		pushResult = h.pushDeviceConfig(device, pushProcessing, pushConfig)
		if pushResult == "synced" {
			confirmDelivered(h.db, device.ID, device.Host, configLastUpdated, stored)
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
func (h *ImageHandler) pushDeviceConfig(device model.Device, processingSettings json.RawMessage, configMap map[string]interface{}) string {
	// Holds the stored password in place until the push is done, so a
	// concurrent frame password change cannot slip in between.
	// At the host loaded with the edit: if it was changed meanwhile, the
	// deferred sync delivers the edit to whichever frame is this device.
	client, release, err := service.FrameClientAt(h.db, device.ID, device.Host)
	if err != nil {
		log.Printf("Could not push config to device %d: %v (will sync on next image fetch)", device.ID, err)
		return "offline"
	}
	defer release()
	if len(processingSettings) > 0 {
		if err := client.PushProcessingSettings(processingSettings); err != nil {
			log.Printf("Could not push processing settings to device %s: %v (will sync on next image fetch)", device.Host, err)
			return configPushFailure(err)
		}
	}
	if err := client.PushConfig(configMap); err != nil {
		log.Printf("Could not push config to device %s: %v (will sync on next image fetch)", device.Host, err)
		return configPushFailure(err)
	}
	return "synced"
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
func confirmDelivered(db *gorm.DB, id uint, host string, version int64, stored [3]string) {
	db.Model(&model.Device{}).
		Where("id = ? AND host = ? AND config_last_updated = ? AND device_config = ? AND "+
			"device_processing_settings = ? AND device_color_palette = ?",
			id, host, version, stored[0], stored[1], stored[2]).
		Update("config_undelivered", false)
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

	if device.DeviceConfig != "" && device.DeviceConfig != "{}" {
		resp["config"] = json.RawMessage(device.DeviceConfig)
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
// Returns empty string if there's nothing to send.
func buildConfigPayload(device *model.Device) string {
	payload := map[string]json.RawMessage{}

	if device.DeviceConfig != "" && device.DeviceConfig != "{}" {
		payload["config"] = json.RawMessage(device.DeviceConfig)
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
func (h *ImageHandler) applyConfigSync(c echo.Context, device *model.Device, deviceFound bool) {
	if !deviceFound {
		return
	}

	deviceConfigTS := int64(0)
	if tsStr := c.Request().Header.Get("X-Config-Last-Updated"); tsStr != "" {
		if ts, err := strconv.ParseInt(tsStr, 10, 64); err == nil {
			deviceConfigTS = ts
		}
	}

	// Device has edits we haven't captured: ask it to stay up and pull them.
	if deviceConfigTS > device.ConfigLastUpdated {
		if device.Host == "" {
			return // remote device we can't reach back to
		}
		c.Response().Header().Set("X-Post-Rotate-Wait-Sec", strconv.Itoa(postRotateWaitSec))
		h.pullDeviceConfigAsync(*device, deviceConfigTS)
		return
	}

	// Server has newer config: push it down. (Nothing to push if we've never
	// recorded a server-side edit, or the device is already current.)
	if device.ConfigLastUpdated <= 0 || device.ConfigLastUpdated <= deviceConfigTS {
		if device.ConfigUndelivered && deviceConfigTS > 0 {
			// The frame reports the stored settings: they reached it after
			// all. Unless an edit stored meanwhile is newer than what it has.
			confirmDelivered(h.db, device.ID, device.Host, device.ConfigLastUpdated,
				[3]string{device.DeviceConfig, device.DeviceProcessingSettings, device.DeviceColorPalette})
		}
		return
	}
	payload := buildConfigPayload(device)
	if payload == "" {
		return
	}
	c.Response().Header().Set("X-Config-Payload", payload)
	log.Printf("Config sync: pushing config to device (server=%d, device=%d)",
		device.ConfigLastUpdated, deviceConfigTS)
}

// pullDeviceConfigAsync fetches the device's current config in the background and
// stores it, catching the server up when config was changed on the device. The
// device keeps its HTTP server up for postRotateWaitSec after rotating (it saw
// X-Post-Rotate-Wait-Sec), so we retry within that window until it answers.
func (h *ImageHandler) pullDeviceConfigAsync(device model.Device, deviceTS int64) {
	if device.Host == "" {
		return
	}
	go func() {
		deadline := time.Now().Add(postRotateWaitSec * time.Second)
		for {
			// A client per attempt, with the password stored at that moment:
			// the frame's password may be changed while this loop waits. The
			// host stays the one that asked, whose timestamp this pull is for.
			client, release, cerr := service.FrameClientAt(h.db, device.ID, device.Host)
			if cerr != nil {
				log.Printf("Config sync: not pulling config for device %d: %v", device.ID, cerr)
				return
			}
			configRaw, err := client.FetchConfig()
			if err == nil {
				updates := map[string]interface{}{
					"device_config":       configRaw,
					"config_last_updated": deviceTS,
				}
				proc, perr := client.FetchProcessingSettings()
				if perr == nil {
					updates["device_processing_settings"] = proc
				}
				palette, lerr := client.FetchPalette()
				if lerr == nil {
					updates["device_color_palette"] = palette
				}
				// With all three fetched, the stored copy is the frame's own.
				if perr == nil && lerr == nil {
					updates["config_undelivered"] = false
				}
				release()
				var parsed struct {
					DisplayOrientation string `json:"display_orientation"`
				}
				if json.Unmarshal([]byte(configRaw), &parsed) == nil && parsed.DisplayOrientation != "" {
					updates["orientation"] = parsed.DisplayOrientation
				}
				if uerr := h.db.Model(&model.Device{}).Where("id = ?", device.ID).Updates(updates).Error; uerr != nil {
					log.Printf("Config sync: failed to store pulled config for device %d: %v", device.ID, uerr)
				} else {
					log.Printf("Config sync: pulled newer config from device %s (ts=%d)", device.Host, deviceTS)
				}
				return
			}
			release()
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
