package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	"gorm.io/gorm"
)

type DeviceServiceDeps struct {
	DB        *gorm.DB
	Settings  *SettingsService
	Processor *ProcessorService
	Pages     *PagePainter
	// Waker wakes a sleeping frame before a push.
	Waker *FrameWaker
	// Pictures keeps what was last sent to each frame.
	Pictures *FramePictures
}

type DeviceService struct {
	db        *gorm.DB
	settings  *SettingsService
	processor *ProcessorService
	pages     *PagePainter
	waker     *FrameWaker
	pictures  *FramePictures
}

func NewDeviceService(deps DeviceServiceDeps) *DeviceService {
	return &DeviceService{
		db:        deps.DB,
		settings:  deps.Settings,
		processor: deps.Processor,
		pages:     deps.Pages,
		waker:     deps.Waker,
		pictures:  deps.Pictures,
	}
}

// SignalWake sends the device's wake signal, see FrameWaker.Signal.
func (s *DeviceService) SignalWake(ctx context.Context, device model.Device) error {
	return s.waker.Signal(ctx, device)
}

// --- CRUD Operations ---

func (s *DeviceService) ListDevices() ([]model.Device, error) {
	var devices []model.Device
	if err := s.db.Find(&devices).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, len(devices))
	for i := range devices {
		ids[i] = devices[i].ID
	}
	bindings, err := ScheduleBindingsFor(s.db, ids)
	if err != nil {
		return nil, err
	}
	setups, err := PageSetupsFor(s.db, ids)
	if err != nil {
		return nil, err
	}
	for i := range devices {
		if devices[i].PageSetups = setups[devices[i].ID]; devices[i].PageSetups == nil {
			devices[i].PageSetups = []model.PageSetup{}
		}
		devices[i].PictureAt = s.pictures.SentAt(devices[i].ID)
		devices[i].PhotoAt = s.pictures.PhotoAt(devices[i].ID)
		devices[i].ScheduleBindings = bindings[devices[i].ID]
		if devices[i].ScheduleBindings == nil {
			devices[i].ScheduleBindings = []model.DeviceScheduleBinding{}
		}
	}
	return devices, nil
}

// SetHTTPPassword stores the password the frame requires on its own HTTP
// API, or forgets it with "", after checking it against the frame: a GET
// /api/config with the new password (with no credential at all for ""), so
// the check never spends one of the frame's guesses on the stored one. Kept
// off UpdateDevice deliberately: that signature is already long, and a
// write-only secret does not belong in a payload the UI round-trips.
//
// A password the frame rejects is not stored, and the error is a
// *FramePasswordError of kind FrameWrongPassword: stored, it would only
// spend the frame's guesses. When the frame cannot confirm the password --
// asleep or unreachable, refusing checks for now (429), open, or on firmware
// without passwords -- it is stored anyway, since the user may be entering
// it ahead of the frame's next wake, and unverified says why it could not be
// confirmed. unverified is nil when the frame confirmed it.
//
// Storing resets auth_required: the flag was about the password this one
// replaces. The exception is forgetting the password of a frame that still
// asks for one, which leaves the server locked out of it -- so the flag is
// set, which is the state the server is then in.
func (s *DeviceService) SetHTTPPassword(id uint, password string) (unverified *FramePasswordError, err error) {
	if err := photoframe.ValidateHTTPPassword(password); err != nil {
		return nil, err
	}

	// Exclusive, like a change on the frame: requests in flight with the old
	// password finish, and record what the frame made of it, before the new
	// one is stored -- else a 401 to the old one could land after the store
	// and flag the new one. The check below goes to the frame directly, not
	// through FrameClient, which would wait on this very lock.
	l := frameCredLock(id)
	l.Lock()
	defer l.Unlock()

	var device model.Device
	if err := s.db.Select("id", "host").First(&device, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrDeviceNotFound
		}
		return nil, err
	}

	authRequired := false
	if device.Host == "" {
		unverified = &FramePasswordError{Kind: FrameNoHost}
	} else if check := checkFramePassword(device.Host, password); check != nil {
		if check.Kind == FrameWrongPassword {
			if password != "" {
				return nil, check
			}
			// Forgotten as asked, but the frame still wants one.
			check.NoneStored = true
			authRequired = true
		}
		unverified = check
	}

	updates := map[string]interface{}{"http_password": password}
	if !authRequired {
		updates["auth_required"] = false
		updates["auth_failed_at"] = nil
	}
	res := s.db.Model(&model.Device{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrDeviceNotFound
	}
	if authRequired {
		// The check that was refused went out just now, under this hold, so
		// nothing sent before it is still out to clear the flag it sets.
		now := time.Now()
		recordFrameAuth(s.db, id, photoframe.Answer{Status: http.StatusUnauthorized, SentAt: now, ReceivedAt: now})
	}
	return unverified, nil
}

// ErrDeviceNotFound is returned when an id names no device.
var ErrDeviceNotFound = errors.New("device not found")

func (s *DeviceService) AddDevice(host, httpPassword string, enableCollage, showDate, showPhotoDate, showWeather bool, weatherLat, weatherLon float64, layout string, displayMode string, showCalendar bool, calendarID string, dateFormat string) (*model.Device, error) {
	// Try to fetch device info (works on LAN, fails for remote devices)
	var name, otaDeviceID string
	var width, height int
	var orientation, boardName, displayType string

	var deviceConfig, deviceProc, devicePalette string
	var wake model.Device // only its wake target
	var authRequired bool
	var authFailedAt *time.Time

	// A frame with its own HTTP API password must be probed with it, or every
	// fetch below 401s and the device lands with placeholder defaults.
	pfClient := photoframe.NewClientWithPassword(host, httpPassword)
	sysInfo, err := pfClient.FetchSystemInfo()
	if err != nil {
		if frameStatus(err) == http.StatusUnauthorized {
			// The frame wants a password this server does not have, or not
			// the one given. Noted on the device, so the webapp asks for it
			// right away instead of the device just looking unreachable.
			log.Printf("Device at %s refused the password it was added with (%v); adding it without its settings", host, err)
			authRequired = true
			now := time.Now()
			authFailedAt = &now
		} else {
			log.Printf("Could not reach device at %s (may be remote): %v", host, err)
		}
		// Use defaults for unreachable devices; dimensions will be updated on first image request
		name = host
		width = 800
		height = 480
		orientation = "landscape"
	} else {
		name = sysInfo.DeviceName
		otaDeviceID, _ = sysInfo.DeviceID.(string)
		width = sysInfo.Width
		height = sysInfo.Height
		boardName = sysInfo.BoardName
		displayType = model.KnownDisplayType(sysInfo.DisplayType)

		configRaw, cfgErr := pfClient.FetchConfig()
		if cfgErr == nil {
			deviceConfig = StripWakeConfig(configRaw)
			var parsed struct {
				DisplayOrientation string `json:"display_orientation"`
			}
			if json.Unmarshal([]byte(configRaw), &parsed) == nil && parsed.DisplayOrientation != "" {
				orientation = parsed.DisplayOrientation
			}
		}

		UpdateWakeTarget(&wake, sysInfo)

		if procRaw, err := pfClient.FetchProcessingSettings(); err == nil {
			deviceProc = procRaw
		}
		if paletteRaw, err := pfClient.FetchPalette(); err == nil {
			devicePalette = paletteRaw
		}
	}

	if name == "" {
		name = host
	}
	if width == 0 || height == 0 {
		width = 800
		height = 480
	}
	if orientation == "" {
		orientation = "landscape"
	}

	if displayMode == "" {
		displayMode = "cover"
	}

	device := &model.Device{
		HTTPPassword:             httpPassword,
		OTADeviceID:              otaDeviceID,
		AuthRequired:             authRequired,
		AuthFailedAt:             authFailedAt,
		BTWakeMAC:                wake.BTWakeMAC,
		BTWakeMode:               wake.BTWakeMode,
		BTWakeReady:              wake.BTWakeReady,
		Name:                     name,
		Host:                     host,
		Width:                    width,
		Height:                   height,
		Orientation:              orientation,
		BoardName:                boardName,
		DisplayType:              displayType,
		EnableCollage:            enableCollage,
		ShowDate:                 showDate,
		ShowPhotoDate:            showPhotoDate,
		ShowWeather:              showWeather,
		WeatherLat:               weatherLat,
		WeatherLon:               weatherLon,
		Layout:                   layout,
		DisplayMode:              displayMode,
		ShowCalendar:             showCalendar,
		CalendarID:               calendarID,
		DateFormat:               dateFormat,
		DeviceConfig:             deviceConfig,
		FrameConfig:              deviceConfig,
		StatusURLFilled:          StatusURLFilled(deviceConfig),
		DeviceProcessingSettings: deviceProc,
		DeviceColorPalette:       devicePalette,
	}
	if err := s.db.Create(device).Error; err != nil {
		return nil, err
	}
	// AfterFind has not run on a freshly created row.
	device.HTTPPasswordSet = device.HTTPPassword != ""
	device.FrameID = device.OTADeviceID
	return device, nil
}

// RememberFrameID stores the ID of a frame that could not be asked for it when
// it was added: its status reports name it.
func RememberFrameID(db *gorm.DB, id uint, host string, info *photoframe.SystemInfo) {
	if info == nil {
		return
	}
	if frameID, _ := info.DeviceID.(string); frameID != "" {
		db.Model(&model.Device{}).Where("id = ? AND host = ? AND ota_device_id = ''", id, host).
			UpdateColumn("ota_device_id", frameID)
	}
}

// reportedColumns are written as the frame reports them: saving a copy loaded
// earlier could undo a report made meanwhile.
var reportedColumns = []string{"reported_state", "seen_at", "battery_level", "battery_reported_at",
	"firmware_version", "status_url_filled"}

// UpdateDevice writes only fields the server owns or shares with the device
// (Name, Host, Orientation, and the render/overlay settings). It never
// contacts the device, so offline edits succeed — shared fields (Name,
// Orientation) propagate to the device via the separate updateDeviceConfig
// path (push-if-online, else X-Config-Payload on next fetch).
//
// Hardware-derived fields (Width, Height, BoardName, DeviceConfig,
// DeviceProcessingSettings, DeviceColorPalette) are only written by
// AddDevice and RefreshDeviceFromHardware.
func (s *DeviceService) UpdateDevice(id uint, name, host, orientation string, enableCollage, showDate, showPhotoDate, showWeather bool, weatherLat, weatherLon float64, aiProvider, aiModel, aiPrompt string, layout string, displayMode string, showCalendar bool, calendarID string, dateFormat string) (*model.Device, error) {
	// It may change the host, and with it reset the frame's refusal (below).
	// That needs the lock held exclusively, like a password change, so a
	// request already on its way to the old host finishes, and records that
	// frame's answer, before the new host is stored -- else a late 401 from
	// the old frame would land on the new one. Any other edit takes it
	// shared, as before: a new name must not wait two minutes behind a push
	// to a frame that has stopped answering. The host is peeked at under the
	// shared lock to choose, and checked again under the exclusive one.
	l := frameCredLock(id)
	exclusive := false
	var device model.Device
	for {
		if exclusive {
			l.Lock()
		} else {
			l.RLock()
		}
		if err := s.db.First(&device, id).Error; err != nil {
			if exclusive {
				l.Unlock()
			} else {
				l.RUnlock()
			}
			return nil, errors.New("device not found")
		}
		if exclusive || host == device.Host {
			break
		}
		l.RUnlock()
		exclusive = true
	}
	defer func() {
		if exclusive {
			l.Unlock()
		} else {
			l.RUnlock()
		}
	}()

	if name == "" {
		name = device.Name // Keep existing if blank
	}
	if name == "" {
		name = host // Final fallback
	}
	if orientation == "" {
		orientation = device.Orientation
	}
	if displayMode == "" {
		displayMode = "cover"
	}

	hostChanged := host != device.Host
	device.Name = name
	device.Host = host
	device.Orientation = orientation
	device.EnableCollage = enableCollage
	device.ShowDate = showDate
	device.ShowPhotoDate = showPhotoDate
	device.ShowWeather = showWeather
	device.WeatherLat = weatherLat
	device.WeatherLon = weatherLon
	device.AIProvider = aiProvider
	device.AIModel = aiModel
	device.AIPrompt = aiPrompt
	device.Layout = layout
	device.DisplayMode = displayMode
	device.ShowCalendar = showCalendar
	device.CalendarID = calendarID
	device.DateFormat = dateFormat

	// The password is only written by SetHTTPPassword and ChangeFramePassword,
	// and the auth flag by the frame's answers as they come in; saving the
	// copies loaded above could undo a change made meanwhile. A new host is
	// the exception: the password was entered for the old host's frame and
	// is never sent to another address -- it is cleared, to be entered again
	// (the webapp sends it right after this save, or asks once the frame
	// refuses) -- and the refusal flag was the old frame's too.
	omit := append([]string{"device_config", "config_last_updated"}, reportedColumns...)
	if hostChanged {
		device.OTAChannel, device.PendingOTAChannel, device.OTADeviceID = "", "", ""
		device.FrameID = ""
		device.BTWakeMAC, device.BTWakeMode, device.BTWakeReady = "", "", false
		device.HTTPPassword = ""
		device.AuthRequired = false
		device.AuthFailedAt = nil
		// Likewise the stored settings were delivered, if at all, to the
		// old host's frame: the next save pushes them to the new one.
		device.ConfigUndelivered = true
	} else {
		omit = append(omit, "ota_channel", "pending_ota_channel", "ota_device_id", "bt_wake_mac", "bt_wake_mode", "http_password", "auth_required", "auth_failed_at", "config_undelivered")
	}
	if err := s.db.Omit(omit...).Save(&device).Error; err != nil {
		return nil, err
	}
	return &device, nil
}

// RefreshDeviceFromHardware pulls live state from the device (dimensions,
// board name, config, processing settings, palette) and writes it onto the
// stored row. Unlike UpdateDevice this requires the device to be reachable
// and returns an error if any of the critical fetches fail.
func (s *DeviceService) RefreshDeviceFromHardware(id uint) (*model.Device, error) {
	// Not amid a push to the frame or a pull from it; the row as they left it
	mu := FrameSyncLock(s.db, id)
	mu.Lock()
	defer mu.Unlock()
	var device model.Device
	if err := s.db.First(&device, id).Error; err != nil {
		return nil, errors.New("device not found")
	}

	// Held to the end, Save included: a frame password change waits for it.
	// At the loaded host: the data fetched is saved onto that row.
	pfClient, release, err := FrameClientAt(s.db, id, device.Host)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch from device: %w", err)
	}
	defer release()

	sysInfo, err := pfClient.FetchSystemInfo()
	if err != nil {
		return nil, fmt.Errorf("failed to fetch system info: %w", err)
	}
	if sysInfo.DeviceName != "" {
		device.Name = sysInfo.DeviceName
	}
	device.Width = sysInfo.Width
	device.Height = sysInfo.Height
	if sysInfo.BoardName != "" {
		device.BoardName = sysInfo.BoardName
	}
	if dt := model.KnownDisplayType(sysInfo.DisplayType); dt != "" {
		device.DisplayType = dt
	}

	configRaw, err := pfClient.FetchConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to fetch device config: %w", err)
	}
	UpdateWakeTarget(&device, sysInfo)
	configRaw = StripWakeConfig(configRaw)
	device.DeviceConfig = configRaw
	// The frame's own config replaces any edit waiting to be migrated
	device.ScheduleEditPending = false
	device.FrameConfig = configRaw
	device.FrameConfigVersion = 0 // not reported with it
	var parsedConfig struct {
		DisplayOrientation string `json:"display_orientation"`
	}
	if json.Unmarshal([]byte(configRaw), &parsedConfig) == nil && parsedConfig.DisplayOrientation != "" {
		device.Orientation = parsedConfig.DisplayOrientation
	}

	fetchedAll := true
	if procRaw, err := pfClient.FetchProcessingSettings(); err != nil {
		log.Printf("Failed to fetch processing settings from %s: %v", device.Host, err)
		fetchedAll = false
	} else {
		device.DeviceProcessingSettings = procRaw
	}

	if paletteRaw, err := pfClient.FetchPalette(); err != nil {
		log.Printf("Failed to fetch palette from %s: %v", device.Host, err)
		fetchedAll = false
	} else {
		device.DeviceColorPalette = paletteRaw
	}
	// Learned here if not yet known. One already stored stays: this address
	// may be another frame's by now
	frameID, _ := sysInfo.DeviceID.(string)
	// Every stored setting is now the frame's own: nothing is left to deliver.
	if fetchedAll {
		device.ConfigUndelivered = false
	}

	// Refresh writes neither the password nor the host, nor the auth flag:
	// saving the copies loaded above could undo an edit made meanwhile -- or,
	// for the flag, what the frame's answers to these very fetches recorded.
	// Pruned with it, so a save stored in between isn't pruned against it
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(append([]string{"ota_channel", "pending_ota_channel", "ota_device_id", "http_password", "host", "auth_required", "auth_failed_at"}, reportedColumns...)...).Save(&device).Error; err != nil {
			return err
		}
		if StatusURLFilled(device.DeviceConfig) {
			if err := tx.Model(&model.Device{}).Where("id = ?", device.ID).UpdateColumn("status_url_filled", true).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&model.Device{}).Where("id = ? AND host = ? AND ota_device_id = ''", device.ID, device.Host).
			UpdateColumn("ota_device_id", frameID).Error; err != nil {
			return err
		}
		if err := PruneForFrameConfig(tx, device.ID, device.DeviceConfig); err != nil {
			log.Printf("device %d: pruning schedule bindings: %v", device.ID, err)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// The copy returned reports the flag as those answers left it on the row
	// -- cleared by the fetches that went through, set again should the
	// frame have refused one of the optional ones -- rather than the state
	// loaded before them, or one assumed from the required fetches alone.
	// Still under the hold above, so nothing else has changed it since.
	var recorded model.Device
	if err := s.db.Select("auth_required", "auth_failed_at", "ota_device_id").First(&recorded, id).Error; err != nil {
		return nil, err
	}
	device.OTADeviceID, device.FrameID = recorded.OTADeviceID, recorded.FrameID
	device.AuthRequired = recorded.AuthRequired
	device.AuthFailedAt = recorded.AuthFailedAt
	return &device, nil
}

func (s *DeviceService) DeleteDevice(id uint) error {
	// Finish a queued channel change before removal, taking the locks
	// in the same order as delivery.
	defer holdOTAChannel(s.db, id)()
	// Not in the middle of a frame password change, whose result would
	// then have nowhere to be stored.
	defer holdFrameCreds(id)()
	// device_histories, device_album_mappings, device_url_mappings and
	// generative_states are removed automatically via ON DELETE CASCADE
	// (migration 000032, enforced by _foreign_keys=on) — Device has no
	// soft-delete, so this is a real DELETE and the cascade fires. Only api_keys
	// needs explicit handling: its device_id has no FK and tokens are unbound,
	// not deleted, so a token survives the device it pointed at.
	removed := false
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.APIKey{}).
			Where("device_id = ?", id).Update("device_id", nil).Error; err != nil {
			return err
		}
		res := tx.Delete(&model.Device{}, id)
		removed = res.RowsAffected > 0
		return res.Error
	}); err != nil {
		return err
	}
	// Only then: a frame yet to come may get this number
	if removed {
		s.pictures.Forget(id)
	}
	return nil
}

// PicturePath is where the picture last sent to a frame is kept, "" when
// there is none.
func (s *DeviceService) PicturePath(id uint) string {
	if s.pictures.SentAt(id) == nil {
		return ""
	}
	return s.pictures.Path(id)
}

// LargePicturePath is the same for that picture in the size of the panel, or
// the small one where only that was kept.
func (s *DeviceService) LargePicturePath(id uint) string {
	if s.pictures != nil && writtenAt(s.pictures.LargePath(id)) != nil {
		return s.pictures.LargePath(id)
	}
	return s.PicturePath(id)
}

// PhotoPath is the same for the photo it was made from.
func (s *DeviceService) PhotoPath(id uint) string {
	if s.pictures.PhotoAt(id) == nil {
		return ""
	}
	return s.pictures.PhotoPath(id)
}

// --- Push Logic ---

// PhotoTaken is when a photo was taken, for a frame that shows it.
type PhotoTaken struct {
	At *time.Time
	// Local: At is a local wall-clock time (model.Image.PhotoDateLocal)
	Local bool
}

// PushToDevice shows a photo on a frame: in place of the main one of the page it
// shows, on the schedule if given, or by itself without one.
func (s *DeviceService) PushToDevice(ctx context.Context, deviceID uint, schedule *string, imagePath string, taken PhotoTaken) error {
	var device model.Device
	if err := s.db.First(&device, deviceID).Error; err != nil {
		return errors.New("device not found")
	}
	return s.push(ctx, &device, imagePath, taken, nil, pushTo{schedule: schedule})
}

// pageFor is the page a photo sent to a frame is shown on, and as which item.
// Nil: it is shown by itself.
func (s *DeviceService) pageFor(ctx context.Context, device model.Device, schedule *string) (*model.Page, string, error) {
	pages, err := pagesShown(s.db, device, schedule)
	if err != nil {
		return nil, "", err
	}
	w, h := hungSize(&device)
	for _, page := range pages {
		if item, ok := s.pages.mainPhoto(ctx, page, PagePicture{Width: w, Height: h}); ok {
			return page, item, nil
		}
	}
	return nil, "", nil
}

// PreviewPush is the page a photo sent to a frame would be shown on, with it.
// The name is that of the page, "" if the photo would be by itself.
func (s *DeviceService) PreviewPush(ctx context.Context, deviceID uint, schedule *string, photo *ChosenPhoto, fresh bool) (string, PagePreview, error) {
	var device model.Device
	if err := s.db.First(&device, deviceID).Error; err != nil {
		return "", PagePreview{}, ErrDeviceNotFound
	}
	page, item, err := s.pageFor(ctx, device, schedule)
	if err != nil || page == nil {
		return "", PagePreview{}, err
	}
	w, h := hungSize(&device)
	drawn, err := s.pages.PreviewPage(ctx, WidgetPage(page), PagePicture{
		Chosen: photo, Item: item, DisplayMode: displayModeOf(&device, processingOf(&device)),
		Width: w, Height: h, Colors: ColorModelFor(&device),
	}, fresh)
	return page.Name, drawn, err
}

// hungSize is a frame's panel as it hangs.
func hungSize(d *model.Device) (w, h int) {
	w, h = d.Width, d.Height
	if w == 0 || h == 0 {
		w, h = 800, 480
	}
	if (d.Orientation == "portrait" && w > h) || (d.Orientation == "landscape" && w < h) {
		w, h = h, w
	}
	return w, h
}

// processingOf are the processing settings synced from a frame, nil without.
func processingOf(d *model.Device) *photoframe.ProcessingSettings {
	raw := strings.TrimSpace(d.DeviceProcessingSettings)
	if raw == "" || raw == "{}" {
		return nil
	}
	var ps photoframe.ProcessingSettings
	if err := json.Unmarshal([]byte(raw), &ps); err != nil {
		log.Printf("Failed to parse stored processing settings for %s: %v", d.Name, err)
		return nil
	}
	return &ps
}

// displayModeOf is how a photo fills a frame. What the frame has set wins over
// the legacy column.
func displayModeOf(d *model.Device, synced *photoframe.ProcessingSettings) string {
	if synced != nil && synced.ScaleMode != "" {
		return synced.ScaleMode
	}
	if d.DisplayMode != "" {
		return d.DisplayMode
	}
	return "cover"
}

// PhotoPlace is a photo on a page, as a frame or one of its schedules has it.
type PhotoPlace struct {
	PageID     uint
	ScheduleID string // "" for the frame's own
	Item       string
}

// PushPhotoTo shows a photo in its place on a page.
func (s *DeviceService) PushPhotoTo(ctx context.Context, deviceID uint, at PhotoPlace, imagePath string, taken PhotoTaken) error {
	var device model.Device
	if err := s.db.First(&device, deviceID).Error; err != nil {
		return ErrDeviceNotFound
	}
	page, err := PageToShow(s.db, &model.Device{ID: deviceID, ScheduleID: at.ScheduleID, PageID: &at.PageID})
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(page.Items, func(i model.PageItem) bool { return i.ID == at.Item && i.Widget == widget.Photo }) {
		return invalidPage("this frame has no such photo on the page")
	}
	return s.push(ctx, &device, imagePath, taken, nil, pushTo{page: page, item: at.Item})
}

// PushPage shows a page on a frame, whatever the frame's source is.
func (s *DeviceService) PushPage(ctx context.Context, deviceID, pageID uint) error {
	var device model.Device
	if err := s.db.First(&device, deviceID).Error; err != nil {
		return ErrDeviceNotFound
	}
	page, err := pageToPush(s.db, deviceID, pageID)
	if err != nil {
		return err
	}
	return s.push(ctx, &device, "", PhotoTaken{}, nil, pushTo{page: page})
}

// PushToHost processes an image file and pushes it to a target host
// This encapsulates the logic previously in Telegram bot
// Now includes fetching device parameters if configured
func (s *DeviceService) PushToHost(ctx context.Context, device *model.Device, imagePath string, extraOpts map[string]string) error {
	return s.push(ctx, device, imagePath, PhotoTaken{}, extraOpts, pushTo{})
}

// pushTo is where a photo goes on a frame: as that item of the page, "" for the
// one it is around. Without a page, on the one shown on the schedule, see pageFor.
type pushTo struct {
	page     *model.Page
	item     string
	schedule *string
}

// push shows a photo on a frame, or a page, or both.
func (s *DeviceService) push(ctx context.Context, device *model.Device, imagePath string, taken PhotoTaken, extraOpts map[string]string, to pushTo) error {
	// 0. Fetch system info to determine firmware version and optionally device parameters
	processingOpts := make(map[string]string)
	for k, v := range extraOpts {
		processingOpts[k] = v
	}

	if err := s.waker.EnsureAwake(ctx, device); err != nil {
		return fmt.Errorf("failed to push to device: %w", err)
	}

	// Always fetch system info for firmware version check
	pfClient, release, sysInfoErr := FrameClientAt(s.db, device.ID, device.Host)
	var sysInfo *photoframe.SystemInfo
	if sysInfoErr == nil {
		// Its wake target is stored while it is awake, to be known once asleep
		sysInfo, sysInfoErr = pfClient.FetchSystemInfo()
		if sysInfoErr == nil {
			RememberFrameID(s.db, device.ID, device.Host, sysInfo)
		}
		if sysInfoErr == nil && UpdateWakeTarget(device, sysInfo) {
			if err := StoreWakeTarget(s.db, device); err != nil {
				log.Printf("Failed to store the Bluetooth wake target of device %d: %v", device.ID, err)
			}
		}
		release()
	}
	if sysInfoErr != nil {
		// A refused password (401) stays refused and a locked-out frame
		// (429) refuses everything: the push would fail the same way after
		// all the rendering, and a 401 would spend another of the frame's
		// guesses.
		if IsFrameAuthError(sysInfoErr) {
			return fmt.Errorf("failed to push to device: %w", sysInfoErr)
		}
		log.Printf("Failed to fetch system info for %s: %v", device.Name, sysInfoErr)
	}

	// Pick up a display type that was unknown when the device was added
	// (unreachable then) or has changed since
	if sysInfoErr == nil {
		if dt := model.KnownDisplayType(sysInfo.DisplayType); dt != "" && dt != device.DisplayType {
			device.DisplayType = dt
			if err := s.db.Model(&model.Device{}).Where("id = ?", device.ID).Update("display_type", dt).Error; err != nil {
				log.Printf("Failed to store display type for %s: %v", device.Name, err)
			}
		}
	}

	// The frame's image_accept, else its version, may ask for PNG over the
	// default epdgz (a panel that dithers on-device gets PNG from
	// MapProcessingSettings)
	if sysInfoErr != nil || photoframe.NegotiateFormat(sysInfo.ImageAccept, sysInfo.Version) == photoframe.FormatPNG {
		processingOpts["format"] = photoframe.FormatPNG
	}

	// 1. Validate dimensions
	nativeW, nativeH := device.Width, device.Height
	if nativeW == 0 || nativeH == 0 {
		nativeW, nativeH = 800, 480
	}

	// 2. Open and decode the photo
	var srcImg image.Image
	var smallPhoto []byte
	if imagePath != "" {
		var err error
		if srcImg, err = decodeFile(imagePath); err != nil {
			return err
		}
		smallPhoto = SmallPhoto(srcImg)
	}

	page, item := to.page, to.item
	if page == nil {
		var err error
		if page, item, err = s.pageFor(ctx, *device, to.schedule); err != nil {
			return err
		}
	}

	// 4. Apply device orientation to logical dimensions (for overlay rendering)
	orientation := device.Orientation
	logicalW, logicalH := hungSize(device)

	// Parse the device's stored processing settings once; nil if absent or
	// empty. The synced scaleMode decides the overlay layout below, and
	// MapProcessingSettings later maps the rest onto converter options (it
	// still emits the grayscale palette for nil settings and leaves
	// tone/dither to the CLI's defaults, so no zero-valued fallback is
	// needed -- that would have forced exposure/contrast to 0).
	pushSettings := processingOf(device)
	displayMode := displayModeOf(device, pushSettings)

	colors := ColorModelFor(device)

	// Parse the device's stored color palette (JSON string column); nil if
	// absent or empty ("{}"). For grayscale panels this supplies a calibrated
	// gray ramp via Palette.Grays.
	var palette *photoframe.Palette
	if raw := strings.TrimSpace(device.DeviceColorPalette); raw != "" && raw != "{}" {
		var p photoframe.Palette
		if err := json.Unmarshal([]byte(raw), &p); err == nil {
			palette = &p
		} else {
			log.Printf("Failed to parse stored palette for %s: %v", device.Name, err)
		}
	}

	// 5. Draw the page, or the frame's own around the photo
	var finalImg image.Image
	record := func() {}
	pic := PagePicture{Photo: srcImg, Taken: taken, Item: item, DisplayMode: displayMode, Width: logicalW, Height: logicalH, Colors: colors}
	if page != nil {
		painted, err := s.pages.PaintPage(ctx, page, *device, pic)
		if err != nil {
			return fmt.Errorf("render failed: %w", err)
		}
		finalImg, record = painted.Image, painted.Record
	} else if own := ClassicPage(device); len(own.Items) > 0 {
		var err error
		if finalImg, err = s.pages.Paint(ctx, own, pic); err != nil {
			return fmt.Errorf("render failed: %w", err)
		}
	} else {
		finalImg = CropToFaces(srcImg, displayMode, logicalW, logicalH)
	}

	// 6. Process for E-Paper
	// Always pass native panel dimensions. The CLI handles orientation
	// internally (swaps dims, processes, rotates output to native layout).
	opts := map[string]string{
		"dimension":  fmt.Sprintf("%dx%d", nativeW, nativeH),
		"scale-mode": displayMode,
	}
	if orientation != "" {
		opts["orientation"] = orientation
	}

	// Merge processing settings + palette so the CLI quantizes to the right
	// color model. Without this a grayscale panel would fall back to
	// Spectra-6 color quantization. Mirrors what the /image handler does.

	// (The stored processing settings were parsed above, before the render,
	// so the overlay layout and the converter agree on the scale mode.)
	settings := pushSettings

	// Merge the mapped CLI options (palette, tone-mapping, PNG for a panel
	// that dithers on-device, etc.) without clobbering dimension/orientation.
	mapped := s.processor.MapProcessingSettings(settings, palette, colors)
	if page != nil {
		mapped = s.processor.MapPageSettings(settings, palette, colors)
	}
	for k, v := range mapped {
		if k == "dimension" || k == "orientation" {
			continue
		}
		opts[k] = v
	}

	// Merge extra options (device params) last so explicit overrides win.
	for k, v := range processingOpts {
		opts[k] = v
	}

	processedData, large, err := s.processor.ProcessImage(finalImg, opts)
	if err != nil {
		return fmt.Errorf("processing failed: %w", err)
	}

	thumbData := Thumbnail(large)

	// It may have gone to sleep while the image was being rendered
	if err := s.waker.EnsureAwake(ctx, device); err != nil {
		return fmt.Errorf("failed to push to device: %w", err)
	}

	// A fresh client, not the one above: the frame's password may have been
	// changed while the image was being rendered. Same host, though: the
	// image was rendered for the frame there.
	pfClient, release, err = FrameClientAt(s.db, device.ID, device.Host)
	if err != nil {
		return fmt.Errorf("failed to push to device: %w", err)
	}
	defer release()
	if err := pfClient.PushImage(processedData, thumbData); err != nil {
		return fmt.Errorf("failed to push to device: %w", err)
	}
	s.pictures.Keep(device.ID, thumbData, large, smallPhoto)
	record()

	return nil
}

func decodeFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open image: %w", err)
	}
	defer f.Close()
	img, _, err := imageops.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("failed to decode image: %w", err)
	}
	return img, nil
}
