package model

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/btwake"
	"gorm.io/gorm"
)

type Setting struct {
	Key   string `gorm:"primaryKey" json:"key"`
	Value string `json:"value"`
}

const (
	SourceGooglePhotos   = "google_photos"
	SourceGoogleCalendar = "google_calendar" // not a photo source: a Google account whose calendar frames can show
	SourceSynologyPhotos = "synology_photos"
	SourceGallery        = "gallery"
	SourceURLProxy       = "url_proxy"
	SourceAIGeneration   = "ai_generation"
	SourceImmich         = "immich"
	SourceFractal        = "fractal"
	SourceDLA            = "dla"
	// Nextcloud with the Memories app: albums plus timeline collections.
	SourceNextcloudMemories = "nextcloud_memories"
	// Search-topic sources: each user topic becomes a synced album.
	SourceUnsplash = "unsplash"
	SourcePexels   = "pexels"
	// A page of widgets in place of a photo (Page)
	SourcePage = "page"
)

type Image struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	FilePath    string `json:"file_path"`
	Caption     string `json:"caption"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Orientation string `json:"orientation"` // "landscape", "portrait"
	UserID      int64  `json:"user_id"`
	Status      string `json:"status"`                                                                            // pending, shown
	Source      string `gorm:"index:idx_images_source;index:idx_images_source_external,priority:1" json:"source"` // "local", "google_photos", "synology_photos"
	// ExternalID is the source's stable id for this asset (immich UUID, synology
	// photo id as text, unsplash/pexels id). Indexed with Source for dedup; the
	// generic replacement for the old per-source id columns (immich_asset_id,
	// synology_photo_id).
	ExternalID string `gorm:"index:idx_images_source_external,priority:2" json:"external_id"`
	// ConnectionID is the connection (one configured Immich server, one NAS
	// account, ...) this asset was synced from. Nil for sources that have no
	// connections (gallery uploads, Google Photos, topic sources). With it,
	// the same external id can exist once per connection.
	ConnectionID *uint      `gorm:"index" json:"connection_id"`
	ThumbnailKey string     `json:"thumbnail_key"`  // Cache key for Synology
	PhotoTakenAt *time.Time `json:"photo_taken_at"` // Original photo creation/taken date
	// PhotoDateLocal: PhotoTakenAt holds the local wall clock in UTC fields,
	// shown as is rather than converted to the frame's timezone.
	PhotoDateLocal bool           `gorm:"not null;default:false" json:"photo_date_local"`
	CreatedAt      time.Time      `json:"created_at"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`
}

const (
	FrameOnline  = "online"
	FrameOffline = "offline"
	// FrameSilentAfter is when a frame that said it is up counts as gone: it
	// repeats that every 5 minutes, and two reports may get lost.
	FrameSilentAfter = 11 * time.Minute
)

type Device struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `json:"name"`
	Host        string `gorm:"index" json:"host"` // IP or Hostname
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Orientation string `json:"orientation"`
	BoardName   string `json:"board_name"`
	// Display color model reported by the device: "spectra6" (6-color ACeP),
	// "bwry" (black, white, red and yellow),
	// "gc16" (16-level grayscale / IT8951), "gc4" (4-level grayscale, UC8179 on
	// the reTerminal E1001), "bw" (black and white, a UC8179 panel driven in
	// two levels), "skip-dithering" (the panel dithers
	// on its own; see DisplayTypeSkipDithering), or
	// "" (legacy, treated as spectra6).
	DisplayType   string  `json:"display_type" gorm:"default:''"`
	EnableCollage bool    `json:"enable_collage"` // Per-device collage setting
	ShowDate      bool    `json:"show_date"`
	ShowPhotoDate bool    `json:"show_photo_date"`
	ShowWeather   bool    `json:"show_weather"`
	WeatherLat    float64 `json:"weather_lat"`
	WeatherLon    float64 `json:"weather_lon"`
	AIProvider    string  `gorm:"column:ai_provider" json:"ai_provider"`
	AIModel       string  `gorm:"column:ai_model" json:"ai_model"`
	AIPrompt      string  `gorm:"column:ai_prompt" json:"ai_prompt"`
	// Where its pictures come from with the source url_proxy; one at random each time
	ImageURLs   URLList `gorm:"column:image_urls;not null;default:'[]'" json:"image_urls"`
	Layout      string  `json:"layout"`       // "photo_info", "photo_overlay", "side_panel"
	DisplayMode string  `json:"display_mode"` // "cover" or "fit"
	// Palette color name used to letterbox photos in fit mode (passed to
	// epaper-image-convert --background-color). Empty = CLI default (white).
	BackgroundColor string `json:"background_color" gorm:"default:''"`
	// Last battery level the frame reported (X-Battery-Percentage header on
	// image fetches); -1 = never reported
	BatteryLevel      int        `json:"battery_level" gorm:"default:-1"`
	BatteryReportedAt *time.Time `json:"battery_reported_at"`
	// Last firmware version the frame reported (X-Firmware-Version header
	// on image fetches); empty = never reported
	FirmwareVersion string `json:"firmware_version" gorm:"default:''"`
	// ReportedState is FrameOnline or FrameOffline as the frame last said
	// (POST /api/frame-status); empty when it doesn't.
	ReportedState string `json:"-" gorm:"default:''"`
	// StatusURLFilled: the frame's status_url was given this server's address,
	// and stays as its owner leaves it
	StatusURLFilled bool `json:"status_url_filled" gorm:"default:false"`
	// When the frame last sent a request; nil = never
	SeenAt *time.Time `json:"seen_at"`
	// Whether the frame is up, left out when it doesn't report that
	Online *bool `json:"online,omitempty" gorm:"-"`
	// Per-device image source (e.g. "immich"), resolved by the unified /image
	// endpoint. Empty means the device hasn't picked a server-side source.
	Source string `json:"source"`
	// ImageConnectionID narrows a connection-backed Source to one connection
	// (one Immich server, one Synology account...). Nil draws from every
	// connection of the source, which is what every frame did before a
	// source could have several.
	ImageConnectionID *uint  `json:"image_connection_id"`
	ShowCalendar      bool   `json:"show_calendar"`
	CalendarID        string `json:"calendar_id"` // Google Calendar ID (per-device)
	// CalendarConnectionID is the google_calendar connection (the Google
	// account) CalendarID belongs to. Nil falls back to the first connected
	// account, which is what every frame had before accounts were plural.
	CalendarConnectionID *uint  `json:"calendar_connection_id"`
	DateFormat           string `json:"date_format"` // Go time format string, empty = default "Mon, Jan 02"
	// Calendar events the layout shows; 0 = the layout's default for the panel.
	MaxCalendarEvents int `json:"max_calendar_events" gorm:"default:0"`
	// How the frame steps through its photo pool: one of the Rotation* orders.
	RotationOrder string `json:"rotation_order" gorm:"default:'random'"`
	// The page it shows with the source page; remembered on another source
	PageID *uint `json:"page_id"`
	// The albums a photo on a page is picked from, in place of the frame's
	// own selection; set per request
	PageAlbums *[]uint `json:"-" gorm:"-"`
	// The photos already on that page
	PageShown []uint `json:"-" gorm:"-"`
	// What it has on the pages it showed so far, for its schedules too; filled
	// by ListDevices
	PageSetups []PageSetup `json:"page_setups" gorm:"-"`
	// Schedules of the frame that draw from their own source; filled by
	// ListDevices, not stored here.
	ScheduleBindings []DeviceScheduleBinding `json:"schedule_bindings" gorm:"-"`
	// The bound schedule a request is served for ("" for the frame's own
	// settings); set per request by ApplyScheduleBinding.
	ScheduleID string `json:"-" gorm:"-"`
	// Password for the frame's own HTTP API when its owner enabled the
	// optional authentication. Empty = open, the firmware default. Never
	// serialized outward -- the UI posts it and only learns whether one is
	// set (see HTTPPasswordSet on the API response).
	HTTPPassword string `json:"-" gorm:"column:http_password;default:''"`
	// Reported instead of the password itself, so the UI can show whether one
	// is configured without the value ever leaving the server.
	HTTPPasswordSet bool `json:"http_password_set" gorm:"-"`
	// AuthRequired: the frame refused this server's last request for want of
	// the right password (401), so nothing the server does with the frame
	// works until the user enters the frame's password. Cleared by the next
	// request the frame answers, and when a new password is stored.
	// AuthFailedAt is when the refusals started; it stays put while they
	// last, so the webapp can tell a new refusal from the one it already
	// asked about.
	AuthRequired bool       `json:"auth_required" gorm:"default:false"`
	AuthFailedAt *time.Time `json:"auth_failed_at"`
	// OTA channel changes go directly to the frame, outside device config sync.
	OTAChannel        string `json:"-" gorm:"column:ota_channel;default:''"`
	PendingOTAChannel string `json:"-" gorm:"column:pending_ota_channel;default:''"`
	OTADeviceID       string `json:"-" gorm:"column:ota_device_id;default:''"`
	// The same ID for clients that match this frame to one they know. Empty
	// until the frame has told it.
	FrameID string `json:"frame_id" gorm:"-"`
	// When the picture at /api/devices/:id/picture was sent to the frame;
	// filled by ListDevices, left out when there is none.
	PictureAt *time.Time `json:"picture_at,omitempty" gorm:"-"`
	// The same for /api/devices/:id/photo, the photo it was made from
	PhotoAt *time.Time `json:"photo_at,omitempty" gorm:"-"`

	// Kept outside synced settings. The dashboard only needs to know whether to offer Wake.
	BTWakeMAC   string `gorm:"column:bt_wake_mac;default:''" json:"-"`
	BTWakeMode  string `gorm:"column:bt_wake_mode;default:''" json:"-"`
	BTWakeReady bool   `gorm:"-" json:"bt_wake_ready"`
	// Remote config sync fields (JSON blobs synced from/to device)
	DeviceConfig             string `json:"device_config" gorm:"default:'{}'"`
	DeviceProcessingSettings string `json:"device_processing_settings" gorm:"default:'{}'"`
	DeviceColorPalette       string `json:"device_color_palette" gorm:"default:'{}'"`
	ConfigLastUpdated        int64  `json:"config_last_updated" gorm:"default:0"`
	// ConfigUndelivered: the stored settings above have not reached the
	// frame yet (the direct push after an edit failed, and the frame has not
	// picked them up since). Saving them unchanged then retries the push.
	ConfigUndelivered bool `json:"-" gorm:"default:false"`
	// ScheduleEditPending: the stored edit's schedule hasn't reached a
	// format-2 frame that got the rest of it: one in the older form until
	// moved onto the frame's rotate_schedules, or one too large for the
	// config payload until pushed.
	ScheduleEditPending bool `json:"-" gorm:"default:false"`
	// FrameConfig is the config the frame last reported or confirmed, so a
	// config payload sends only the schedule fields that differ from it.
	FrameConfig string `json:"-" gorm:"default:''"`
	// FrameConfigVersion is the frame's config version FrameConfig is of, 0
	// when not known.
	FrameConfigVersion int64     `json:"-" gorm:"default:0"`
	CreatedAt          time.Time `json:"created_at"`
}

// AfterFind fills the fields worked out from others, such as whether a device
// HTTP password is stored, without ever serializing the value. Done as a hook
// so every load path gets it right.
func (d *Device) AfterFind(tx *gorm.DB) error {
	d.HTTPPasswordSet = d.HTTPPassword != ""
	d.FrameID = d.OTADeviceID
	if d.ReportedState != "" {
		up := d.ReportedState == FrameOnline && d.SeenAt != nil && time.Since(*d.SeenAt) < FrameSilentAfter
		d.Online = &up
	}
	d.BTWakeReady = btwake.ValidTarget(d.BTWakeMAC, d.BTWakeMode)
	return nil
}

// IsGrayscale reports whether this device drives a grayscale panel.
func (d *Device) IsGrayscale() bool {
	// A panel that dithers on its own gets full color, whatever the board
	if d.DithersOnDevice() {
		return false
	}
	return strings.HasPrefix(d.DisplayType, "gc") || d.DisplayType == DisplayTypeBW ||
		d.BoardName == "seeedstudio_reterminal_e1003"
}

// GrayLevels is the number of gray levels the device's panel shows: 0 for a
// color panel, 4 for a "gc4" panel, 2 for a black and white ("bw") one, 16
// for any other grayscale one.
func (d *Device) GrayLevels() int {
	switch {
	case !d.IsGrayscale():
		return 0
	case d.DisplayType == "gc4":
		return 4
	case d.DisplayType == DisplayTypeBW:
		return 2
	default:
		return 16
	}
}

// DisplayTypeSkipDithering is reported by a panel that takes plain full-color
// images and quantizes/dithers them itself, with no way to turn that off (e.g.
// a Samsung EMDX e-paper display behind a bridge).
const DisplayTypeSkipDithering = "skip-dithering"

// DisplayTypeBW is reported by a panel driven in plain black and white (a
// 7.5" UC8179 panel on a XIAO EE03/EE04 board): a grayscale panel of two
// levels.
const DisplayTypeBW = "bw"

// DisplayTypeBWRY is reported by a panel with black, white, red and yellow ink
// (PicPak): a Spectra 6 one without blue and green.
const DisplayTypeBWRY = "bwry"

// KnownDisplayType returns t if it is a display type the server knows how to
// serve, and "" otherwise, so a typo or a newer type isn't stored and then
// half-matched (anything starting with "gc" counts as grayscale).
func KnownDisplayType(t string) string {
	switch t {
	case "spectra6", DisplayTypeBWRY, "gc16", "gc4", DisplayTypeBW, DisplayTypeSkipDithering:
		return t
	}
	return ""
}

// DithersOnDevice reports whether the panel does its own quantization and
// dithering, so the server must send it tone-mapped full-color pixels.
func (d *Device) DithersOnDevice() bool {
	return d.DisplayType == DisplayTypeSkipDithering
}

const (
	LayoutPhotoInfo    = "photo_info"
	LayoutPhotoOverlay = "photo_overlay"
	LayoutSidePanel    = "side_panel"
)

// How a frame steps through its photo pool (Device.RotationOrder).
const (
	// Shuffled: every photo once before any repeats
	RotationRandom = "random"
	// By date taken (the date the photo was added when it has none)
	RotationOldestFirst = "oldest_first"
	RotationNewestFirst = "newest_first"
)

// KnownRotationOrder returns o if it is a rotation order, and "" otherwise.
func KnownRotationOrder(o string) string {
	switch o {
	case RotationRandom, RotationOldestFirst, RotationNewestFirst:
		return o
	}
	return ""
}

// MaxCalendarEventsLimit caps Device.MaxCalendarEvents.
const MaxCalendarEventsLimit = 10

type DeviceHistory struct {
	ID       uint      `gorm:"primaryKey" json:"id"`
	DeviceID uint      `gorm:"index" json:"device_id"` // Foreign key to Device
	ImageID  uint      `json:"image_id"`
	ServedAt time.Time `json:"served_at"`
}

type UserSession struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"user_id"`
	TokenID   string    `gorm:"index" json:"-"`
	UserAgent string    `json:"user_agent"`
	IP        string    `json:"ip"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

const (
	AlbumKindReal    = "album"   // a real album from the source
	AlbumKindVirtual = "virtual" // an Immich mode expressed as an album
	AlbumKindFolder  = "folder"  // a Synology folder, with its subfolders

	// Virtual album external IDs: a source's library-wide collections
	// (Immich, Nextcloud Memories) expressed as albums. Albums are scoped
	// per connection, so every connection can have its own "__all__".
	VirtualAll       = "__all__"
	VirtualFavorites = "__favorites__"
	VirtualMemories  = "__memories__"

	ImmichVirtualAll       = VirtualAll
	ImmichVirtualFavorites = VirtualFavorites
	ImmichVirtualMemories  = VirtualMemories
)

// Album is a persisted photo-source album (Immich/Synology). Real albums map
// to a source album by ExternalID; virtual albums (Immich all/favorites/
// memories) use the ImmichVirtual* sentinels. SyncEnabled marks albums the
// server pulls assets for.
type Album struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	Source     string `gorm:"index:idx_albums_source_external,priority:1" json:"source"`
	ExternalID string `gorm:"index:idx_albums_source_external,priority:2" json:"external_id"`
	// ConnectionID is the connection this album belongs to; an external id is
	// unique per connection, so two Immich servers can both have "__all__".
	// Nil for topic sources, which have no connections.
	ConnectionID *uint `gorm:"index" json:"connection_id"`
	// ConnectionName is filled in by ListAlbums for display; not stored.
	ConnectionName string `gorm:"-" json:"connection_name"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // "album" | "virtual" | "folder"
	SyncEnabled    bool   `json:"sync_enabled"`
	// SharePassphrase grants access to a Synology album shared with (not owned
	// by) the logged-in account. Empty for owned albums and other sources.
	SharePassphrase string `json:"-"`
	AssetCount      int    `gorm:"-" json:"asset_count"` // computed live in ListAlbums; not stored
	// NewestPhotoAt is when its latest photo was taken, computed with
	// AssetCount. Nil without photos.
	NewestPhotoAt *time.Time `gorm:"-" json:"newest_photo_at"`
	CoverKey      string     `json:"cover_key"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// ImageAlbumMembership is the many-to-many link between an image (asset) and
// the albums it belongs to. One images row per asset; membership scopes it.
type ImageAlbumMembership struct {
	ImageID uint `gorm:"primaryKey" json:"image_id"`
	AlbumID uint `gorm:"primaryKey" json:"album_id"`
}

// DeviceAlbumMapping binds a device to the albums it draws photos from
// (multiple albums per device, one source per device by convention).
type DeviceAlbumMapping struct {
	DeviceID uint `gorm:"primaryKey" json:"device_id"`
	AlbumID  uint `gorm:"primaryKey" json:"album_id"`
}

// DeviceRoundImage is a photo a frame has shown in its current random round,
// and when it last did. ScheduleID "" is the frame's own round.
type DeviceRoundImage struct {
	DeviceID   uint   `gorm:"primaryKey"`
	ScheduleID string `gorm:"primaryKey;default:''"`
	ImageID    uint   `gorm:"primaryKey"`
	ServedAt   time.Time
}

// DeviceScheduleBinding points one schedule of a frame (its rotate_schedules
// id) at its own photo source; schedules without one use the frame's.
type DeviceScheduleBinding struct {
	DeviceID          uint   `gorm:"primaryKey" json:"device_id"`
	ScheduleID        string `gorm:"primaryKey" json:"schedule_id"`
	Source            string `json:"source"`
	ImageConnectionID *uint  `json:"image_connection_id"`
	RotationOrder     string `json:"rotation_order" gorm:"default:'random'"`
	// The schedule's URL when bound: kept while the schedule still has it.
	// Empty while the schedule is on storage: any that may be this server's
	URL string `json:"url" gorm:"default:''"`
	// What AI Generation makes for it; without a prompt, the frame's
	AIProvider string `gorm:"column:ai_provider;default:''" json:"ai_provider"`
	AIModel    string `gorm:"column:ai_model;default:''" json:"ai_model"`
	AIPrompt   string `gorm:"column:ai_prompt;default:''" json:"ai_prompt"`
	// Its own addresses for url_proxy; without any, the frame's
	ImageURLs URLList `gorm:"column:image_urls;not null;default:'[]'" json:"image_urls"`
	// The page it shows with the source page; remembered on another source
	PageID *uint `json:"page_id"`
	// Whether two photos go together; nil for what the frame is set to
	Collage *bool `json:"collage"`
}

// Page is a layout with widgets that any frame can show.
type Page struct {
	ID     uint       `gorm:"primaryKey" json:"id"`
	Name   string     `json:"name"`
	Layout string     `json:"layout"`
	Items  []PageItem `gorm:"serializer:json" json:"items"`
	HTML   string     `json:"html,omitempty"` // Of the layout "html", which names its items
	// Settings are for the page's own settings. HTML has them in it.
	Settings  map[string]any `gorm:"serializer:json" json:"settings,omitempty"`
	Position  int            `json:"-"` // In the list, before its age
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// PageItem is a widget in a zone of the page's layout.
type PageItem struct {
	// The spot it is in, for the setups of the page to refer to
	ID       string         `json:"id,omitempty"`
	Zone     string         `json:"zone"`
	Widget   string         `json:"widget"`
	Size     string         `json:"size,omitempty"`         // Of a card: wide, tall or large
	Color    string         `json:"color,omitempty"`        // Of a card, "" for the widget's own
	Text     string         `json:"text_color,omitempty"`   // On a card, "" for one that can be read
	Accent   string         `json:"accent_color,omitempty"` // Of what stands out there
	Scale    float64        `json:"scale,omitempty"`        // Of its text in HTML, 0 for 1
	Settings map[string]any `json:"settings"`
	// Open is a placeholder in HTML: each frame has the widget it likes there,
	// and Widget is empty if the page has none to start with
	Open  bool   `json:"open,omitempty"`
	Label string `json:"label,omitempty"`
}

// WholePage is the spot for the page's own settings. No item can have it as ID.
const WholePage = "*"

// NoWidget in a spot leaves it empty.
const NoWidget = "none"

// Spot is what a frame has in a spot of a page: settings in place of the
// page's, perhaps for another widget.
type Spot struct {
	Widget   string         `json:"widget,omitempty"` // "" for the page's
	Settings map[string]any `json:"settings,omitempty"`
}

// PageSetup is what a frame, or one of its schedules, has on a page. It is
// kept while another page or source is shown.
type PageSetup struct {
	DeviceID   uint            `gorm:"primaryKey" json:"device_id"`
	ScheduleID string          `gorm:"primaryKey" json:"schedule_id"`
	PageID     uint            `gorm:"primaryKey" json:"page_id"`
	Spots      map[string]Spot `gorm:"serializer:json" json:"spots"` // by PageItem.ID
}

// DeviceScheduleAlbumMapping is a bound schedule's album selection, kept per
// source like DeviceAlbumMapping.
type DeviceScheduleAlbumMapping struct {
	DeviceID   uint   `gorm:"primaryKey" json:"device_id"`
	ScheduleID string `gorm:"primaryKey" json:"schedule_id"`
	AlbumID    uint   `gorm:"primaryKey" json:"album_id"`
}

// ValidScheduleID reports whether id is a frame schedule id: 8 lowercase hex.
func ValidScheduleID(id string) bool {
	if len(id) != 8 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ImageSources are the sources a frame or a schedule can draw from.
var ImageSources = []string{SourceGallery, SourceImmich, SourceNextcloudMemories, SourceSynologyPhotos,
	SourceGooglePhotos, SourceUnsplash, SourcePexels, SourceURLProxy, SourceAIGeneration, SourceFractal, SourceDLA,
	SourcePage}

// KnownImageSource reports whether s is one of ImageSources.
func KnownImageSource(s string) bool {
	for _, v := range ImageSources {
		if v == s {
			return true
		}
	}
	return false
}

// GenerativeState persists the rolling state for a procedural image source
// (fractal zoom counter, DLA occupancy grids, etc.). Keyed on (DeviceID, Source)
// so a device can switch sources without losing its progress in either.
type GenerativeState struct {
	DeviceID  uint      `gorm:"primaryKey" json:"device_id"`
	Source    string    `gorm:"primaryKey" json:"source"`
	State     []byte    `json:"-"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Connection is one configured instance of a photo provider: one Immich
// server, one Synology account, one Google account, one Unsplash or Pexels
// API key. The source string stays
// the provider type; albums and images hang off the connection, so several
// connections of the same type can coexist. Config holds the user-entered
// settings (credentials included) as JSON; State holds what the server learned
// on its own (a NAS session, an OAuth token) so a user edit never races it. Both stay out of JSON responses;
// the handler reports a redacted view.
type Connection struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Source    string    `gorm:"index" json:"source"`
	Name      string    `json:"name"`
	Enabled   bool      `json:"enabled"`
	Config    string    `gorm:"default:'{}'" json:"-"`
	State     string    `gorm:"default:'{}'" json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ConnectionSources are the source types that are configured as connections.
var ConnectionSources = []string{SourceImmich, SourceNextcloudMemories, SourceSynologyPhotos, SourceGooglePhotos, SourceUnsplash, SourcePexels, SourceGoogleCalendar}

// TopicSources are the connection sources whose albums are search topics
// (stock-photo search by keyword).
var TopicSources = []string{SourceUnsplash, SourcePexels}

// IsTopicSource reports whether a source is a search-topic source.
func IsTopicSource(source string) bool {
	for _, s := range TopicSources {
		if s == source {
			return true
		}
	}
	return false
}

// IsConnectionSource reports whether a source type is configured through
// connections rather than through flat settings keys.
func IsConnectionSource(source string) bool {
	for _, s := range ConnectionSources {
		if s == source {
			return true
		}
	}
	return false
}

// ImmichConfig is Connection.Config for an Immich connection.
type ImmichConfig struct {
	URL    string `json:"url"`
	APIKey string `json:"api_key"`
	// MemoryMode selects the "memories" lanes: "all" (every year, default) or
	// "latest" (the most recent year only).
	MemoryMode              string `json:"memory_mode"`
	AutoSyncEnabled         bool   `json:"auto_sync_enabled"`
	AutoSyncIntervalMinutes int    `json:"auto_sync_interval_minutes"`
}

// NextcloudConfig is Connection.Config for a Nextcloud Memories connection.
// AppPassword is a Nextcloud app password (Settings → Security), used with
// Username for HTTP Basic auth.
type NextcloudConfig struct {
	URL         string `json:"url"`
	Username    string `json:"username"`
	AppPassword string `json:"app_password"`
	// UserID is the account the synced photos came from; kept after sign-out.
	UserID string `json:"user_id"`
	// MemoryMode selects the "on this day" years: "all" (default) or
	// "latest" (the most recent year only), as for Immich.
	MemoryMode              string `json:"memory_mode"`
	AutoSyncEnabled         bool   `json:"auto_sync_enabled"`
	AutoSyncIntervalMinutes int    `json:"auto_sync_interval_minutes"`
}

// SynologyConfig is Connection.Config for a Synology Photos connection.
type SynologyConfig struct {
	URL                     string `json:"url"`
	Account                 string `json:"account"`
	Password                string `json:"password"`
	SkipCert                bool   `json:"skip_cert"`
	AutoSyncEnabled         bool   `json:"auto_sync_enabled"`
	AutoSyncIntervalMinutes int    `json:"auto_sync_interval_minutes"`
}

// TopicConfig is Connection.Config for an Unsplash or Pexels connection: the
// API key and how its topics are synced.
type TopicConfig struct {
	APIKey string `json:"api_key"`
	// RandomizeResults samples random pages of each topic's results on every
	// sync, so the albums rotate instead of keeping the top results.
	RandomizeResults        bool `json:"randomize_results"`
	AutoSyncEnabled         bool `json:"auto_sync_enabled"`
	AutoSyncIntervalMinutes int  `json:"auto_sync_interval_minutes"`
}

// SynologyState is Connection.State for a Synology Photos connection: the
// DSM session the server holds, restored across restarts.
type SynologyState struct {
	SID   string `json:"sid"`
	DID   string `json:"did"`
	Token string `json:"token"`
}

// GoogleState is Connection.State for a Google Photos or Google Calendar
// connection: the OAuth
// token Google issued for that account, refreshed in place, plus the account
// email for display. A Google connection has no Config; the OAuth client id
// and secret are global settings shared by every Google connection.
type GoogleState struct {
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expiry       time.Time `json:"expiry,omitempty"`
	Email        string    `json:"email,omitempty"`
}

// Connected reports whether the token can still be used: valid now, or
// refreshable.
func (st GoogleState) Connected() bool {
	if st.RefreshToken != "" {
		return true
	}
	return st.AccessToken != "" && st.Expiry.After(time.Now())
}

// DecodeConfig unmarshals Config into v. An empty Config is the zero value.
func (c *Connection) DecodeConfig(v any) error {
	if strings.TrimSpace(c.Config) == "" {
		return nil
	}
	return json.Unmarshal([]byte(c.Config), v)
}

// EncodeConfig stores v as Config.
func (c *Connection) EncodeConfig(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.Config = string(b)
	return nil
}

// DecodeState unmarshals State into v. An empty State is the zero value.
func (c *Connection) DecodeState(v any) error {
	if strings.TrimSpace(c.State) == "" {
		return nil
	}
	return json.Unmarshal([]byte(c.State), v)
}

// ImmichConfig decodes Config for an Immich connection (zero value on error).
func (c *Connection) ImmichConfig() ImmichConfig {
	var cfg ImmichConfig
	_ = c.DecodeConfig(&cfg)
	return cfg
}

// NextcloudConfig decodes Config for a Nextcloud Memories connection (zero
// value on error).
func (c *Connection) NextcloudConfig() NextcloudConfig {
	var cfg NextcloudConfig
	_ = c.DecodeConfig(&cfg)
	return cfg
}

// SynologyConfig decodes Config for a Synology connection (zero value on error).
func (c *Connection) SynologyConfig() SynologyConfig {
	var cfg SynologyConfig
	_ = c.DecodeConfig(&cfg)
	return cfg
}

// TopicConfig decodes Config for an Unsplash or Pexels connection (zero value
// on error).
func (c *Connection) TopicConfig() TopicConfig {
	var cfg TopicConfig
	_ = c.DecodeConfig(&cfg)
	return cfg
}

// SynologyState decodes State for a Synology connection (zero value on error).
func (c *Connection) SynologyState() SynologyState {
	var st SynologyState
	_ = c.DecodeState(&st)
	return st
}

// GoogleState decodes State for a Google Photos connection (zero value on error).
func (c *Connection) GoogleState() GoogleState {
	var st GoogleState
	_ = c.DecodeState(&st)
	return st
}
