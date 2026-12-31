package service

// Album-scoped photo selection shared by the DB-backed sources. Kept separate
// from photosource_helpers.go so the album feature stays self-contained.

import (
	"errors"
	"fmt"
	"math"
	"time"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// DeviceAlbumIDs returns the album row IDs a device is bound to for the given
// source. An empty result means "no per-device selection" — callers fall back
// to the whole-source pool (preserving legacy behavior).
func DeviceAlbumIDs(db *gorm.DB, deviceID uint, source string) []uint {
	var ids []uint
	db.Model(&model.DeviceAlbumMapping{}).
		Joins("JOIN albums ON albums.id = device_album_mappings.album_id").
		Where("device_album_mappings.device_id = ? AND albums.source = ?", deviceID, source).
		Pluck("device_album_mappings.album_id", &ids)
	return ids
}

// SelectedAlbumIDs returns the albums of source a frame request draws from:
// the bound schedule's selection (device.ScheduleID) or the frame's own, of
// connection conn only when it is set.
func SelectedAlbumIDs(db *gorm.DB, device *model.Device, source string, conn *uint) []uint {
	if device.PageAlbums != nil {
		return *device.PageAlbums
	}
	table := "device_album_mappings"
	q := db.Model(&model.DeviceAlbumMapping{}).Where("device_album_mappings.device_id = ?", device.ID)
	if device.ScheduleID != "" {
		table = "device_schedule_album_mappings"
		q = db.Model(&model.DeviceScheduleAlbumMapping{}).
			Where(table+".device_id = ? AND "+table+".schedule_id = ?", device.ID, device.ScheduleID)
	}
	q = q.Joins("JOIN albums ON albums.id = "+table+".album_id").Where("albums.source = ?", source)
	if conn != nil {
		q = q.Where("albums.connection_id = ?", *conn)
	}
	var ids []uint
	q.Pluck(table+".album_id", &ids)
	return ids
}

// PickDBPhotoForDevice picks a photo of source for one frame: from the
// connection it is bound to (none: every connection of the source) and,
// within that, from the albums it selected there (none: that whole pool), in
// the frame's rotation order. A nil device gets a random photo of the whole
// pool. Album selections are kept per connection so a frame can be switched
// away and back; the selections of connections the frame is not on play no
// part here.
func PickDBPhotoForDevice(db *gorm.DB, source string, device *model.Device, q PickQuery) (model.Image, error) {
	if device == nil {
		return pickDBPhoto(db, source, nil, model.RotationRandom, q)
	}
	order := device.RotationOrder
	conn := device.ImageConnectionID
	albumIDs := SelectedAlbumIDs(db, device, source, conn)
	if conn == nil {
		return pickDBPhoto(db, source, albumIDs, order, q)
	}
	return pickDBPhoto(db.Where("images.connection_id = ?", *conn), source, albumIDs, order, q)
}

// PickRandomDBPhotoForAlbums is PickRandomDBPhoto restricted to images that are
// members of the given album IDs. With no album IDs it falls back to the
// whole-source pool, so devices without a binding keep working as before.
func PickRandomDBPhotoForAlbums(
	db *gorm.DB, source, orientationFilter string, albumIDs, excludeIDs []uint,
) (model.Image, error) {
	return pickDBPhoto(db, source, albumIDs, model.RotationRandom,
		PickQuery{Orientation: orientationFilter, ExcludeIDs: excludeIDs})
}

// takenKey orders photos by date taken, or added when there is none.
// julianday() compares the stored times across their UTC offsets.
const takenKey = "julianday(COALESCE(%[1]s.photo_taken_at, %[1]s.created_at))"

// NewestFirst orders a query of images by date taken, the latest first.
func NewestFirst(q *gorm.DB) *gorm.DB {
	return q.Order(fmt.Sprintf(takenKey, "images") + " DESC").Order("images.id DESC")
}

// AlbumPhotos sums up the photos an album has now.
type AlbumPhotos struct {
	AlbumID uint
	Count   int
	Taken   float64 // the latest one's date, as a Julian day
}

// Newest is when the latest photo was taken, or added if that is unknown.
func (a AlbumPhotos) Newest() time.Time {
	const unixEpoch = 2440587.5
	return time.UnixMilli(int64(math.Round((a.Taken - unixEpoch) * 24 * 60 * 60 * 1000))).UTC()
}

// AlbumSummaries has every album with photos, by its row id.
func AlbumSummaries(db *gorm.DB) map[uint]AlbumPhotos {
	var rows []AlbumPhotos
	db.Model(&model.ImageAlbumMembership{}).
		Select("image_album_memberships.album_id AS album_id, COUNT(*) AS count, " +
			"MAX(" + fmt.Sprintf(takenKey, "images") + ") AS taken").
		Joins("JOIN images ON images.id = image_album_memberships.image_id AND images.deleted_at IS NULL").
		Group("image_album_memberships.album_id").
		Scan(&rows)
	byID := make(map[uint]AlbumPhotos, len(rows))
	for _, row := range rows {
		byID[row.AlbumID] = row
	}
	return byID
}

// pickDBPhoto is the shared query: db may already carry a filter on the
// images table (the connection a frame is bound to).
func pickDBPhoto(db *gorm.DB, source string, albumIDs []uint, order string, q PickQuery) (model.Image, error) {
	query := db.Model(&model.Image{}).Where("images.source = ?", source)
	if len(albumIDs) > 0 {
		query = query.Joins("JOIN image_album_memberships m ON m.image_id = images.id").
			Where("m.album_id IN ?", albumIDs)
	}
	if len(q.ExcludeIDs) > 0 {
		query = query.Where("images.id NOT IN ?", q.ExcludeIDs)
	}
	if q.Orientation != "" {
		query = query.Where("images.orientation IN ?", []string{q.Orientation, "auto"})
	}
	if q.SkipShownBy != 0 {
		query = query.Where("images.id NOT IN (SELECT image_id FROM device_round_images WHERE device_id = ? AND schedule_id = ?)",
			q.SkipShownBy, q.Schedule)
	}

	switch order {
	case model.RotationOldestFirst, model.RotationNewestFirst:
		key := fmt.Sprintf(takenKey, "images")
		cmp, dir := ">", "ASC"
		if order == model.RotationNewestFirst {
			cmp, dir = "<", "DESC"
		}
		if q.After != 0 {
			after := "(SELECT " + fmt.Sprintf(takenKey, "a") + " FROM images a WHERE a.id = ?)"
			query = query.Where(
				"("+key+" "+cmp+" "+after+" OR ("+key+" = "+after+" AND images.id "+cmp+" ?))",
				q.After, q.After, q.After)
		}
		query = query.Order(key + " " + dir).Order("images.id " + dir)
	default:
		query = query.Order("RANDOM()")
	}

	var item model.Image
	err := query.First(&item).Error
	return item, err
}

// ImageConnectionFor checks a frame's requested connection binding against
// its source: a built-in source takes none, and a connection-backed one takes
// nil ("any connection") or the id of a connection of that very source. It
// returns the value to store or an error fit for a 400.
func ImageConnectionFor(db *gorm.DB, source string, id *uint) (*uint, error) {
	if id == nil || *id == 0 || !isConnectionSource(source) {
		return nil, nil
	}
	var conn model.Connection
	if err := db.First(&conn, *id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("connection %d not found", *id)
		}
		return nil, err
	}
	if conn.Source != source {
		return nil, fmt.Errorf("connection %d is a %s connection, not %s", *id, conn.Source, source)
	}
	return id, nil
}

func isConnectionSource(source string) bool {
	for _, s := range model.ConnectionSources {
		if s == source {
			return true
		}
	}
	return false
}
