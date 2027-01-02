package service

// Shared building blocks for the DB-backed photo sources (gallery, immich,
// synology, google_photos). Each per-source plugin owns its own DB filter
// and image loader; everything else — random selection with exclusion
// fallback, orientation-aware smart collage, photo-date lookup — lives here
// so the plugins stay small and uniform.

import (
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/faces"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

// PickQuery narrows one pick from a frame's photo pool.
type PickQuery struct {
	// "landscape" or "portrait" ("auto" photos always match); empty: any
	Orientation string
	ExcludeIDs  []uint
	// Random order: skip the photos this device showed in its current round
	// (of the bound schedule Schedule, "" for the frame's own)
	SkipShownBy uint
	Schedule    string
	// Date order: the photo to continue after; 0 starts from the first
	After uint
}

// PhotoPicker selects one DB photo record for a PickQuery. Different sources
// use different filter clauses, but the contract is the same.
type PhotoPicker func(q PickQuery) (model.Image, error)

// PhotoLoader decodes the underlying photo bytes for a DB record into an
// image. Synology / Immich call out to their services; gallery and Google
// Photos read from local files.
type PhotoLoader func(item model.Image) (image.Image, error)

// RunDBPhotoFlow is the shared workflow every DB-backed photo source uses:
// optionally compose a smart collage when the photo orientation mismatches
// the device, otherwise pick + load one photo, then look up PhotoTakenAt
// if the device shows photo dates. The two callbacks (pick / load) are
// the per-source bits.
func RunDBPhotoFlow(
	req *imagesource.Request,
	db *gorm.DB,
	pick PhotoPicker,
	load PhotoLoader,
) (*imagesource.Response, error) {
	var img, first image.Image
	var ids []uint
	var cursor uint
	var err error

	rot := newRotation(db, req.Device, req.Source)
	if req.Device != nil && req.Device.EnableCollage {
		img, first, ids, cursor, err = smartCollage(rot, req.Orientation, req.Width, req.Height, req.ExcludeIDs, pick, load)
	} else {
		var item model.Image
		item, img, err = pickAndLoad(rot, pick, load, req.Orientation, req.ExcludeIDs, nil)
		if err == nil {
			ids = []uint{item.ID}
		}
	}
	if err != nil {
		return nil, err
	}

	resp := &imagesource.Response{Image: img, First: first, ImageIDs: ids, CursorID: cursor}
	if req.Device != nil && req.Device.ShowPhotoDate && len(ids) > 0 && ids[0] != 0 {
		var stored model.Image
		if e := db.Select("photo_taken_at", "photo_date_local").First(&stored, ids[0]).Error; e == nil {
			resp.PhotoTakenAt = stored.PhotoTakenAt
			resp.PhotoDateLocal = stored.PhotoDateLocal
		}
	}
	return resp, nil
}

// PickRandomDBPhoto returns a random model.Image of the whole source pool,
// optionally filtered by orientation ("landscape" / "portrait" — "auto" is
// always matched alongside) and excluding ids.
func PickRandomDBPhoto(db *gorm.DB, source, orientationFilter string, excludeIDs []uint) (model.Image, error) {
	return pickDBPhoto(db, source, nil, model.RotationRandom,
		PickQuery{Orientation: orientationFilter, ExcludeIDs: excludeIDs})
}

// rotation is how one request steps through a frame's pool (#81).
type rotation struct {
	db       *gorm.DB
	deviceID uint // 0: no frame, so a plain random pick
	schedule string
	order    string
	// The round's photos: this source's, of the bound connection if any
	pool *gorm.DB
	// The photo of this pool the frame showed last
	last uint
	// Those already on the same page, not recorded yet: only again if there is
	// no other
	shown []uint
}

func newRotation(db *gorm.DB, device *model.Device, source string) rotation {
	if device == nil {
		return rotation{order: model.RotationRandom}
	}
	pool := db.Model(&model.Image{}).Unscoped().Select("id").Where("source = ?", source)
	if device.ImageConnectionID != nil {
		pool = pool.Where("connection_id = ?", *device.ImageConnectionID)
	}
	r := rotation{db: db, deviceID: device.ID, schedule: device.ScheduleID, order: device.RotationOrder, pool: pool, shown: device.PageShown}
	var last []uint
	db.Model(&model.DeviceRoundImage{}).
		Where("device_id = ? AND schedule_id = ? AND image_id IN (?)", device.ID, device.ScheduleID, pool).
		Order("served_at DESC").Limit(1).Pluck("image_id", &last)
	if len(last) > 0 {
		r.last = last[0]
	}
	return r
}

func (r rotation) dateOrder() bool {
	return r.order == model.RotationOldestFirst || r.order == model.RotationNewestFirst
}

// next picks the photo to show, trying each orientation in turn. In date
// order it is the one after the last shown, wrapping to the first. In random
// order it is one the frame hasn't shown this round, avoiding recent ones
// while it can; once the round has shown them all, a new round starts if
// newRound allows it. failed photos are never picked.
func (r rotation) next(pick PhotoPicker, orientations []string, recent, failed []uint, newRound bool) (model.Image, error) {
	gone := append(append([]uint(nil), r.shown...), failed...)
	both := append(append([]uint(nil), recent...), gone...)
	item, err := model.Image{}, gorm.ErrRecordNotFound
	for _, o := range orientations {
		var tries []PickQuery
		switch {
		case r.dateOrder():
			tries = []PickQuery{
				{Orientation: o, ExcludeIDs: gone, After: r.last},
				{Orientation: o, ExcludeIDs: gone},
			}
		case r.deviceID == 0:
			tries = []PickQuery{{Orientation: o, ExcludeIDs: both}}
			if len(recent) > 0 {
				tries = append(tries, PickQuery{Orientation: o, ExcludeIDs: gone})
			}
		default:
			tries = []PickQuery{{Orientation: o, ExcludeIDs: both, SkipShownBy: r.deviceID, Schedule: r.schedule}}
			if len(recent) > 0 {
				tries = append(tries, PickQuery{Orientation: o, ExcludeIDs: gone, SkipShownBy: r.deviceID, Schedule: r.schedule})
			}
		}
		for _, q := range tries {
			if item, err = pick(q); err == nil {
				return item, nil
			}
		}
		if r.deviceID == 0 || r.dateOrder() {
			continue
		}
		// The round has shown every photo: not the last one again straight away
		if item, err = pick(PickQuery{Orientation: o, ExcludeIDs: append(append([]uint(nil), gone...), r.last)}); err != nil {
			item, err = pick(PickQuery{Orientation: o, ExcludeIDs: gone})
		}
		if err == nil {
			if newRound {
				r.newRound()
			}
			return item, nil
		}
	}
	if len(r.shown) > 0 {
		r.shown = nil
		return r.next(pick, orientations, recent, failed, newRound)
	}
	return item, err
}

// newRound forgets what the frame showed this round of the pool, but not the
// rounds of its other sources, connections and schedules.
func (r rotation) newRound() {
	if err := r.db.Where("device_id = ? AND schedule_id = ? AND image_id IN (?)", r.deviceID, r.schedule, r.pool).
		Delete(&model.DeviceRoundImage{}).Error; err != nil {
		log.Printf("device %d: starting a new round: %v", r.deviceID, err)
	}
}

// orientationsFor is the device orientation, then any.
func orientationsFor(orientation string) []string {
	if orientation == "" {
		return []string{""}
	}
	return []string{orientation, ""}
}

// maxPhotoLoadAttempts bounds how many different photos one request tries
// to load before giving up, so a single broken or unreachable photo (deleted
// upstream, NAS 404, corrupt file) doesn't fail the whole refresh — issue #61.
const maxPhotoLoadAttempts = 3

// pickAndLoad picks a photo with rotation.next and loads it. When a
// load fails, that photo is appended to *failedIDs and another one is picked,
// up to maxPhotoLoadAttempts. If the pool runs dry after a load failure, the
// load error is returned rather than the picker's "record not found", since
// photos do exist — they just can't be loaded.
func pickAndLoad(
	rot rotation,
	pick PhotoPicker,
	load PhotoLoader,
	orientation string,
	excludeIDs []uint,
	failedIDs *[]uint,
) (model.Image, image.Image, error) {
	if failedIDs == nil {
		failedIDs = new([]uint)
	}
	var lastErr error
	for attempt := 1; attempt <= maxPhotoLoadAttempts; attempt++ {
		item, err := rot.next(pick, orientationsFor(orientation), excludeIDs, *failedIDs, true)
		if err != nil {
			if lastErr != nil {
				return model.Image{}, nil, fmt.Errorf("%d photo(s) failed to load and no other photo is available: %w", len(*failedIDs), lastErr)
			}
			return model.Image{}, nil, err
		}
		img, err := load(item)
		if err == nil {
			return item, img, nil
		}
		logPhotoLoadFailure(item, attempt, err)
		*failedIDs = append(*failedIDs, item.ID)
		lastErr = err
	}
	// Date order continues past them next time, not stuck retrying them
	rot.skipPast(lastOf(*failedIDs))
	return model.Image{}, nil, fmt.Errorf("%d photos in a row failed to load: %w", maxPhotoLoadAttempts, lastErr)
}

// item0 is the last of ids, 0 for none.
func lastOf(ids []uint) uint {
	if len(ids) == 0 {
		return 0
	}
	return ids[len(ids)-1]
}

// skipPast makes id the photo date order continues after.
func (r rotation) skipPast(id uint) {
	if r.deviceID == 0 || !r.dateOrder() || id == 0 {
		return
	}
	row := model.DeviceRoundImage{DeviceID: r.deviceID, ScheduleID: r.schedule, ImageID: id, ServedAt: time.Now().UTC()}
	if err := r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "device_id"}, {Name: "schedule_id"}, {Name: "image_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"served_at"}),
	}).Create(&row).Error; err != nil {
		log.Printf("device %d: skipping photos that failed to load: %v", r.deviceID, err)
	}
}

func logPhotoLoadFailure(item model.Image, attempt int, err error) {
	log.Printf("photo %d (source %s, external id %q) failed to load (attempt %d/%d): %v",
		item.ID, item.Source, item.ExternalID, attempt, maxPhotoLoadAttempts, err)
}

// smartCollage fetches one or two photos and composes them into a collage
// when the first photo's orientation doesn't match the device's. The
// callbacks let each source pick / load through its own backend. In date
// order it also returns the photo to continue after when that isn't the
// second one (0 otherwise). first is a collage's first photo by itself.
func smartCollage(
	rot rotation,
	orientation string,
	screenW, screenH int,
	excludeIDs []uint,
	pick PhotoPicker,
	load PhotoLoader,
) (collage, first image.Image, ids []uint, cursor uint, err error) {
	// Prefer the explicit device orientation; fall back to the aspect ratio.
	devicePortrait := screenH > screenW
	if orientation == "portrait" {
		devicePortrait = true
	} else if orientation == "landscape" {
		devicePortrait = false
	}

	// The collage composes across orientations, so the first pick stays
	// orientation-agnostic — its shape decides single vs. collage.
	var failedIDs []uint
	item1, img1, err := pickAndLoad(rot, pick, load, "", excludeIDs, &failedIDs)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	servedIDs := []uint{item1.ID}

	bounds := img1.Bounds()
	isPhotoPortrait := bounds.Dy() > bounds.Dx()
	if isPhotoPortrait == devicePortrait {
		return img1, nil, servedIDs, 0, nil
	}

	// Each collage slot has the *opposite* shape of the device: a
	// portrait device stacks two landscape-shaped slots vertically, a
	// landscape device places two portrait-shaped slots side-by-side.
	// We only reach this branch when the first photo's orientation
	// differs from the device's, so the first photo already matches the
	// slot shape — request a second photo of the same orientation.
	targetType := "landscape"
	if isPhotoPortrait {
		targetType = "portrait"
	}

	// A second photo that fails to load is skipped and another one tried;
	// photos that already failed stay excluded even without history.
	var img2 image.Image
	for attempt := 1; attempt <= maxPhotoLoadAttempts && img2 == nil; attempt++ {
		skip := append([]uint{item1.ID}, failedIDs...)
		// The next photo of that orientation after the first; never a new round
		second := rot
		second.last = item1.ID
		item2, err := second.next(pick, []string{targetType}, excludeIDs, skip, false)
		if err != nil || item2.ID == item1.ID {
			break
		}
		if img2, err = load(item2); err != nil {
			logPhotoLoadFailure(item2, attempt, err)
			failedIDs = append(failedIDs, item2.ID)
			img2 = nil
			continue
		}
		servedIDs = append(servedIDs, item2.ID)
	}
	if img2 == nil {
		log.Printf("smartCollage: no different %s photo found, using same photo twice", targetType)
		img2 = img1
		servedIDs = append(servedIDs, item1.ID)
	} else if rot.dateOrder() {
		// Not past photos skipped only to fill the second slot
		after := rot
		after.last = item1.ID
		if next, err := after.next(pick, []string{""}, excludeIDs, failedIDs, false); err != nil || next.ID != servedIDs[1] {
			cursor = item1.ID
		}
	}

	if devicePortrait {
		return createVerticalCollage(img1, img2, screenW, screenH), img1, servedIDs, cursor, nil
	}
	return createHorizontalCollage(img1, img2, screenW, screenH), img1, servedIDs, cursor, nil
}

// CropToFaces crops a photo to the shape of w × h with its faces in view. It
// returns the photo itself when a crop around its center will do, which is what
// the converter makes, and for fit.
func CropToFaces(photo image.Image, displayMode string, w, h int) image.Image {
	if displayMode == "fit" {
		return photo
	}
	x, y := faces.Crop(photo, w, h)
	if x == 0.5 && y == 0.5 {
		return photo
	}
	return imageops.CropCover(photo, w, h, x, y)
}

// drawSlot crops a photo to its place in a collage, with its faces in view.
func drawSlot(dst *image.RGBA, slot image.Rectangle, photo image.Image) {
	x, y := faces.Crop(photo, slot.Dx(), slot.Dy())
	imageops.DrawCoverAt(dst, slot, photo, x, y)
}

func createVerticalCollage(img1, img2 image.Image, width, height int) image.Image {
	slotHeight := height / 2
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	drawSlot(dst, image.Rect(0, 0, width, slotHeight), img1)
	drawSlot(dst, image.Rect(0, slotHeight, width, height), img2)
	return dst
}

func createHorizontalCollage(img1, img2 image.Image, width, height int) image.Image {
	slotWidth := width / 2
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	drawSlot(dst, image.Rect(0, 0, slotWidth, height), img1)
	drawSlot(dst, image.Rect(slotWidth, 0, width, height), img2)
	return dst
}

// ResolveLocalPath handles path differences between docker (/data/...) and
// local dev (./data/...). Used by sources that store photos on disk
// (gallery, google_photos). Returns the original path if nothing resolves.
func ResolveLocalPath(dataDir, path string) string {
	if _, err := os.Stat(path); err == nil {
		return path
	}
	for _, prefix := range []string{"/data/", "/app/data/"} {
		if strings.HasPrefix(path, prefix) {
			rel := strings.TrimPrefix(path, prefix)
			candidate := filepath.Join(dataDir, rel)
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
	}
	return path
}

// LoadLocalPhoto opens a model.Image record stored on disk and decodes it.
func LoadLocalPhoto(dataDir string, item model.Image) (image.Image, error) {
	resolved := ResolveLocalPath(dataDir, item.FilePath)
	f, err := os.Open(resolved)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := imageops.Decode(f)
	return img, err
}
