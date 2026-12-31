package service

// A frame shows exactly what its owner chose: a source, perhaps one
// connection of it, perhaps some albums of that. Whatever a frame currently
// draws from cannot be removed while it does, because the frame would
// silently move to a wider pool (every connection of the provider, the whole
// gallery). The owner points the frame elsewhere first. A schedule with a
// source of its own counts as its frame drawing from it.
//
// A frame's album selections are remembered per source and per connection,
// so it can be switched away and back without picking again. Selections for
// a source or connection the frame is not on are inert: they do not hold up
// a deletion, and the deletion clears them (the mappings cascade with the
// albums).
//
// What a frame only keeps -- the binding of a schedule its stored config no
// longer fetches from here (until the edit reaches the frame, or for when a
// storage schedule returns), its own source when no stored schedule uses it
// -- never holds up a removal either: a removal of what it draws from
// releases it first (releaseRetained).

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// InUseError says what could not be removed and which frames draw from it.
type InUseError struct {
	What    string // e.g. `the connection "Home"`, `the album "Trips"`
	Devices []model.Device
}

func (e *InUseError) Error() string {
	return fmt.Sprintf("%s is used by %s: %s. Change their Image Source first.",
		e.What, plural(len(e.Devices), "frame"), strings.Join(e.DeviceNames(), ", "))
}

// DeviceNames lists the frames by name (host when unnamed), in id order.
func (e *InUseError) DeviceNames() []string {
	names := make([]string, 0, len(e.Devices))
	for _, d := range e.Devices {
		if d.Name != "" {
			names = append(names, d.Name)
		} else {
			names = append(names, d.Host)
		}
	}
	return names
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// FramesUsingConnection returns the frames that draw from the connection:
// bound to it as their image source, showing its calendar (a frame with the
// calendar switched off only remembers the account), or on "any connection"
// of its source with one of its albums selected (its loss would change what
// they show).
func FramesUsingConnection(db *gorm.DB, conn model.Connection) ([]model.Device, error) {
	// What draws from it: the connection itself, or one of its albums
	albums := db.Model(&model.Album{}).Select("id").Where("connection_id = ?", conn.ID)
	calendars, err := pagesWithCalendar(db, conn.ID)
	if err != nil {
		return nil, err
	}
	refs := retainedRefs{
		binding: func(b model.DeviceScheduleBinding) bool {
			return b.ImageConnectionID != nil && *b.ImageConnectionID == conn.ID ||
				b.PageID != nil && slices.Contains(calendars, *b.PageID)
		},
		device: func(d model.Device) bool {
			return d.ImageConnectionID != nil && *d.ImageConnectionID == conn.ID
		},
	}
	return releasedUnlessUsed(db, refs, albums, func(db *gorm.DB) ([]model.Device, error) {
		return framesOnConnection(db, conn)
	})
}

func framesOnConnection(db *gorm.DB, conn model.Connection) ([]model.Device, error) {
	calendars, err := pagesWithCalendar(db, conn.ID)
	if err != nil {
		return nil, err
	}
	var devices []model.Device
	err = db.Model(&model.Device{}).
		Where("image_connection_id = ? OR (calendar_connection_id = ? AND show_calendar = ?)", conn.ID, conn.ID, true).
		Or("source = ? AND image_connection_id IS NULL AND id IN (?)", conn.Source,
			db.Model(&model.DeviceAlbumMapping{}).Select("device_album_mappings.device_id").
				Joins("JOIN albums ON albums.id = device_album_mappings.album_id").
				Where("albums.connection_id = ?", conn.ID)).
		Or("page_id IN ?", calendars).
		Or("id IN (?)", db.Model(&model.DeviceScheduleBinding{}).Select("device_id").Where("page_id IN ?", calendars)).
		// The same for the frame's schedules with a source of their own
		Or("id IN (?)", db.Model(&model.DeviceScheduleBinding{}).Select("device_id").
			Where("image_connection_id = ?", conn.ID)).
		Or("id IN (?)", db.Table("device_schedule_bindings b").Select("b.device_id").
			Joins("JOIN device_schedule_album_mappings m ON m.device_id = b.device_id AND m.schedule_id = b.schedule_id").
			Joins("JOIN albums ON albums.id = m.album_id").
			Where("b.source = ? AND b.image_connection_id IS NULL AND albums.connection_id = ?", conn.Source, conn.ID)).
		Order("id").Find(&devices).Error
	return devices, err
}

// FramesUsingAlbums returns the frames that draw from any of the albums: on
// the album's source, and on its connection or on "any connection".
func FramesUsingAlbums(db *gorm.DB, albumIDs []uint) ([]model.Device, error) {
	if len(albumIDs) == 0 {
		return nil, nil
	}
	albums := db.Model(&model.Album{}).Select("id").Where("id IN ?", albumIDs)
	return releasedUnlessUsed(db, retainedRefs{}, albums, func(db *gorm.DB) ([]model.Device, error) {
		return framesOnAlbums(db, albumIDs)
	})
}

func framesOnAlbums(db *gorm.DB, albumIDs []uint) ([]model.Device, error) {
	var devices []model.Device
	err := db.Model(&model.Device{}).
		Where("id IN (?)", db.Model(&model.DeviceAlbumMapping{}).Select("device_album_mappings.device_id").
			Joins("JOIN albums ON albums.id = device_album_mappings.album_id").
			Joins("JOIN devices d ON d.id = device_album_mappings.device_id").
			Where("device_album_mappings.album_id IN ?", albumIDs).
			Where("d.source = albums.source").
			Where("d.image_connection_id IS NULL OR albums.connection_id IS NULL OR d.image_connection_id = albums.connection_id")).
		Or("id IN (?)", db.Table("device_schedule_album_mappings m").Select("m.device_id").
			Joins("JOIN albums ON albums.id = m.album_id").
			Joins("JOIN device_schedule_bindings b ON b.device_id = m.device_id AND b.schedule_id = m.schedule_id").
			Where("m.album_id IN ?", albumIDs).
			Where("b.source = albums.source").
			Where("b.image_connection_id IS NULL OR albums.connection_id IS NULL OR b.image_connection_id = albums.connection_id")).
		Order("id").Find(&devices).Error
	return devices, err
}

// errInUse rolls back the release of a removal that is refused.
var errInUse = errors.New("in use")

// releasedUnlessUsed releases what is retained and returns the frames using
// it, keeping the release only when there are none: a refused removal
// changes nothing.
func releasedUnlessUsed(db *gorm.DB, refs retainedRefs, albums *gorm.DB,
	using func(*gorm.DB) ([]model.Device, error)) ([]model.Device, error) {
	var devices []model.Device
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := releaseRetained(tx, refs, albums); err != nil {
			return err
		}
		var err error
		if devices, err = using(tx); err != nil {
			return err
		}
		if len(devices) > 0 {
			return errInUse
		}
		return nil
	})
	if errors.Is(err, errInUse) {
		err = nil
	}
	return devices, err
}

// retainedRefs say which bindings and frame sources refer to what is being
// removed, besides selecting one of its albums.
type retainedRefs struct {
	binding func(model.DeviceScheduleBinding) bool
	device  func(model.Device) bool
}

// releaseRetained drops the schedule bindings and frame sources that no
// schedule of the stored config uses, and that refer to what is
// being removed: by refs, or by selecting one of albums (a subquery of ids).
func releaseRetained(db *gorm.DB, refs retainedRefs, albums *gorm.DB) error {
	var devices []model.Device
	if err := db.Select("id", "source", "image_connection_id", "device_config").Find(&devices).Error; err != nil {
		return err
	}
	bindings, err := ScheduleBindingsFor(db, deviceIDs(devices))
	if err != nil {
		return err
	}
	// Who selected one of the albums
	type key struct {
		device   uint
		schedule string
	}
	// Only selections of the binding's own source and connection: one it
	// remembers from another source isn't what it serves from
	var picks []model.DeviceScheduleAlbumMapping
	if err := db.Table("device_schedule_album_mappings m").Select("m.device_id, m.schedule_id").
		Joins("JOIN albums ON albums.id = m.album_id").
		Joins("JOIN device_schedule_bindings b ON b.device_id = m.device_id AND b.schedule_id = m.schedule_id").
		Where("m.album_id IN (?)", albums).
		Where("b.source = albums.source").
		Where("b.image_connection_id IS NULL OR albums.connection_id IS NULL OR b.image_connection_id = albums.connection_id").
		Scan(&picks).Error; err != nil {
		return err
	}
	scheduleRefs := map[key]bool{}
	for _, m := range picks {
		scheduleRefs[key{m.DeviceID, m.ScheduleID}] = true
	}
	var deviceIDsPicking []uint
	if err := db.Table("device_album_mappings dm").
		Joins("JOIN albums ON albums.id = dm.album_id").
		Joins("JOIN devices d ON d.id = dm.device_id").
		Where("dm.album_id IN (?)", albums).
		Where("d.source = albums.source").
		Where("d.image_connection_id IS NULL OR albums.connection_id IS NULL OR d.image_connection_id = albums.connection_id").
		Pluck("dm.device_id", &deviceIDsPicking).Error; err != nil {
		return err
	}
	devicePicks := map[uint]bool{}
	for _, id := range deviceIDsPicking {
		devicePicks[id] = true
	}

	for _, d := range devices {
		desired, ok := scheduleSources(d.DeviceConfig)
		if !ok {
			continue // older firmware: all it has is in use
		}
		active := map[string]bool{}
		var retained []string
		for _, b := range bindings[d.ID] {
			if s, has := desired[b.ScheduleID]; has && boundURL(b, s) {
				// With only a page it draws from the frame's source
				active[b.ScheduleID] = b.Source != ""
			} else if scheduleRefs[key{d.ID, b.ScheduleID}] || (refs.binding != nil && refs.binding(b)) {
				retained = append(retained, b.ScheduleID)
			}
		}
		if err := clearScheduleBindings(db, d.ID, retained); err != nil {
			return err
		}
		refers := devicePicks[d.ID] || (refs.device != nil && refs.device(d))
		if d.Source == "" || !refers || usesOwnSource(desired, active) {
			continue
		}
		if err := db.Model(&model.Device{}).Where("id = ?", d.ID).
			Updates(map[string]interface{}{"source": "", "image_connection_id": nil}).Error; err != nil {
			return err
		}
	}
	return nil
}

// usesOwnSource reports whether a stored schedule may fetch from this server
// without a binding of its own, so with the frame's source.
func usesOwnSource(desired map[string]scheduleSource, active map[string]bool) bool {
	for id, s := range desired {
		if s.mayFetchHere() && !active[id] {
			return true
		}
	}
	return false
}

func deviceIDs(devices []model.Device) []uint {
	ids := make([]uint, len(devices))
	for i := range devices {
		ids[i] = devices[i].ID
	}
	return ids
}
