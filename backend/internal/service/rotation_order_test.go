package service

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

func setupRotationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupAlbumDB(t)
	require.NoError(t, db.AutoMigrate(&model.DeviceHistory{}, &model.DeviceRoundImage{}))
	return db
}

func mkRotationDevice(t *testing.T, db *gorm.DB, order string) *model.Device {
	t.Helper()
	dev := &model.Device{Host: "frame.local", RotationOrder: order}
	require.NoError(t, db.Create(dev).Error)
	return dev
}

func mkTakenImage(t *testing.T, db *gorm.DB, ext, orientation string, taken *time.Time) model.Image {
	t.Helper()
	img := model.Image{ExternalID: ext, Source: model.SourceImmich, Status: "pending",
		Orientation: orientation, PhotoTakenAt: taken}
	require.NoError(t, db.Create(&img).Error)
	return img
}

func at(s string) *time.Time {
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &v
}

// serve runs one rotation the way the /image handler does: the last 50
// served photos as history, the pick, then the record.
func serve(t *testing.T, db *gorm.DB, dev *model.Device, orientation string) []uint {
	t.Helper()
	return serveFrom(t, db, dev, model.SourceImmich, orientation)
}

func serveFrom(t *testing.T, db *gorm.DB, dev *model.Device, source, orientation string) []uint {
	t.Helper()
	var history []uint
	db.Model(&model.DeviceHistory{}).Where("device_id = ?", dev.ID).
		Order("served_at desc").Limit(historyKept).Pluck("image_id", &history)
	w, h := 800, 480
	if orientation == "portrait" {
		w, h = 480, 800
	}
	req := &imagesource.Request{Device: dev, Source: source, Orientation: orientation,
		Width: w, Height: h, ExcludeIDs: history}
	pick := func(q PickQuery) (model.Image, error) {
		return PickDBPhotoForDevice(db, source, dev, q)
	}
	resp, err := RunDBPhotoFlow(req, db, pick, stubLoader)
	require.NoError(t, err)
	require.NoError(t, RecordServed(db, dev.ID, dev.ScheduleID, resp.ImageIDs))
	return resp.ImageIDs
}

func serveOne(t *testing.T, db *gorm.DB, dev *model.Device) uint {
	t.Helper()
	ids := serve(t, db, dev, "")
	require.Len(t, ids, 1)
	return ids[0]
}

// A small album shows every photo once per round, though history covers it
// all, and a new round doesn't start with the photo just shown (#81).
func TestRandomOrder_ShowsEveryPhotoOncePerRound(t *testing.T) {
	db := setupRotationDB(t)
	for _, ext := range []string{"a", "b", "c", "d", "e"} {
		mkTakenImage(t, db, ext, "landscape", nil)
	}
	dev := mkRotationDevice(t, db, model.RotationRandom)

	prev := uint(0)
	for round := 0; round < 4; round++ {
		seen := map[uint]bool{}
		for i := 0; i < 5; i++ {
			id := serveOne(t, db, dev)
			assert.False(t, seen[id], "round %d repeated photo %d", round, id)
			assert.NotEqual(t, prev, id, "the same photo twice in a row")
			seen[id] = true
			prev = id
		}
	}
}

// A photo added mid-round joins it; a deleted one is never picked.
func TestRandomOrder_AddedPhotoJoinsTheRound(t *testing.T) {
	db := setupRotationDB(t)
	a := mkTakenImage(t, db, "a", "landscape", nil)
	b := mkTakenImage(t, db, "b", "landscape", nil)
	gone := mkTakenImage(t, db, "gone", "landscape", nil)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	require.NoError(t, db.Delete(&gone).Error)

	first := serveOne(t, db, dev)
	added := mkTakenImage(t, db, "c", "landscape", nil)
	rest := []uint{serveOne(t, db, dev), serveOne(t, db, dev)}
	assert.ElementsMatch(t, []uint{a.ID, b.ID, added.ID}, append(rest, first))
}

// Without a photo of the frame's orientation the round still runs over the
// others, instead of restarting on every pick.
func TestRandomOrder_RoundWithoutOrientationMatch(t *testing.T) {
	db := setupRotationDB(t)
	for _, ext := range []string{"a", "b", "c"} {
		mkTakenImage(t, db, ext, "landscape", nil)
	}
	dev := mkRotationDevice(t, db, model.RotationRandom)
	seen := map[uint]bool{}
	for i := 0; i < 3; i++ {
		ids := serve(t, db, dev, "portrait")
		require.Len(t, ids, 1)
		assert.False(t, seen[ids[0]])
		seen[ids[0]] = true
	}
}

// Date order steps through the dates taken, compared across UTC offsets and
// falling back to the date added, then wraps to the first.
func TestDateOrder_OldestAndNewestFirst(t *testing.T) {
	db := setupRotationDB(t)
	// 2020-01-01 09:00+08:00 is 01:00 UTC, before 2020-01-01T02:00Z
	early := mkTakenImage(t, db, "early", "landscape", at("2020-01-01T09:00:00+08:00"))
	mid := mkTakenImage(t, db, "mid", "landscape", at("2020-01-01T02:00:00Z"))
	late := mkTakenImage(t, db, "late", "landscape", at("2023-06-01T00:00:00Z"))
	undated := mkTakenImage(t, db, "undated", "landscape", nil) // added now

	dev := mkRotationDevice(t, db, model.RotationOldestFirst)
	var got []uint
	for i := 0; i < 6; i++ {
		got = append(got, serveOne(t, db, dev))
	}
	assert.Equal(t, []uint{early.ID, mid.ID, late.ID, undated.ID, early.ID, mid.ID}, got)

	newest := mkRotationDevice(t, db, model.RotationNewestFirst)
	got = nil
	for i := 0; i < 5; i++ {
		got = append(got, serveOne(t, db, newest))
	}
	assert.Equal(t, []uint{undated.ID, late.ID, mid.ID, early.ID, undated.ID}, got)
}

// Photos with the same date keep a stable order, by id.
func TestDateOrder_SameDate(t *testing.T) {
	db := setupRotationDB(t)
	when := at("2021-05-05T10:00:00Z")
	a := mkTakenImage(t, db, "a", "landscape", when)
	b := mkTakenImage(t, db, "b", "landscape", when)
	c := mkTakenImage(t, db, "c", "landscape", when)
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)
	got := []uint{serveOne(t, db, dev), serveOne(t, db, dev), serveOne(t, db, dev), serveOne(t, db, dev)}
	assert.Equal(t, []uint{a.ID, b.ID, c.ID, a.ID}, got)
}

// A photo added with an earlier date than the cursor waits for the next pass;
// one deleted ahead of it is skipped, and so is the cursor's own deletion.
func TestDateOrder_AddedAndDeletedPhotos(t *testing.T) {
	db := setupRotationDB(t)
	p1 := mkTakenImage(t, db, "1", "landscape", at("2020-01-01T00:00:00Z"))
	p2 := mkTakenImage(t, db, "2", "landscape", at("2020-02-01T00:00:00Z"))
	p3 := mkTakenImage(t, db, "3", "landscape", at("2020-03-01T00:00:00Z"))
	p4 := mkTakenImage(t, db, "4", "landscape", at("2020-04-01T00:00:00Z"))
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)

	assert.Equal(t, p1.ID, serveOne(t, db, dev))
	assert.Equal(t, p2.ID, serveOne(t, db, dev))
	older := mkTakenImage(t, db, "0", "landscape", at("2019-01-01T00:00:00Z"))
	require.NoError(t, db.Delete(&p2).Error) // the cursor
	require.NoError(t, db.Delete(&p3).Error)
	assert.Equal(t, p4.ID, serveOne(t, db, dev))
	assert.Equal(t, older.ID, serveOne(t, db, dev))
	assert.Equal(t, p1.ID, serveOne(t, db, dev))
}

// A portrait frame in date order skips landscape photos while it has
// portrait ones.
func TestDateOrder_PrefersTheFrameOrientation(t *testing.T) {
	db := setupRotationDB(t)
	p1 := mkTakenImage(t, db, "p1", "portrait", at("2020-01-01T00:00:00Z"))
	mkTakenImage(t, db, "l", "landscape", at("2020-02-01T00:00:00Z"))
	p2 := mkTakenImage(t, db, "p2", "portrait", at("2020-03-01T00:00:00Z"))
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)
	var got []uint
	for i := 0; i < 3; i++ {
		ids := serve(t, db, dev, "portrait")
		require.Len(t, ids, 1)
		got = append(got, ids[0])
	}
	assert.Equal(t, []uint{p1.ID, p2.ID, p1.ID}, got)
}

// A collage in date order fills its second slot with the next photo of that
// shape after the first.
func TestDateOrder_Collage(t *testing.T) {
	db := setupRotationDB(t)
	p1 := mkTakenImage(t, db, "p1", "portrait", at("2020-01-01T00:00:00Z"))
	p2 := mkTakenImage(t, db, "p2", "portrait", at("2020-02-01T00:00:00Z"))
	p3 := mkTakenImage(t, db, "p3", "portrait", at("2020-03-01T00:00:00Z"))
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)
	dev.EnableCollage = true

	// A landscape frame puts two portrait photos side by side
	portraitLoader := func(model.Image) (image.Image, error) {
		return image.NewRGBA(image.Rect(0, 0, 10, 20)), nil
	}
	collage := func() []uint {
		req := &imagesource.Request{Device: dev, Source: model.SourceImmich, Orientation: "landscape",
			Width: 800, Height: 480}
		pick := func(q PickQuery) (model.Image, error) {
			return PickDBPhotoForDevice(db, model.SourceImmich, dev, q)
		}
		resp, err := RunDBPhotoFlow(req, db, pick, portraitLoader)
		require.NoError(t, err)
		require.NoError(t, RecordServed(db, dev.ID, "", resp.ImageIDs))
		return resp.ImageIDs
	}
	assert.Equal(t, []uint{p1.ID, p2.ID}, collage())
	assert.Equal(t, []uint{p3.ID, p1.ID}, collage())
}

// A collage's second photo doesn't move date order past the photos skipped
// to find one of its shape: they come next.
func TestDateOrder_CollageKeepsTheSkippedPhotos(t *testing.T) {
	db := setupRotationDB(t)
	a := mkTakenImage(t, db, "a", "portrait", at("2020-01-01T00:00:00Z"))
	b := mkTakenImage(t, db, "b", "landscape", at("2020-02-01T00:00:00Z"))
	c := mkTakenImage(t, db, "c", "portrait", at("2020-03-01T00:00:00Z"))
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)
	dev.EnableCollage = true

	shaped := func(item model.Image) (image.Image, error) {
		if item.Orientation == "portrait" {
			return image.NewRGBA(image.Rect(0, 0, 10, 20)), nil
		}
		return image.NewRGBA(image.Rect(0, 0, 20, 10)), nil
	}
	rotate := func() []uint {
		req := &imagesource.Request{Device: dev, Source: model.SourceImmich, Orientation: "landscape",
			Width: 800, Height: 480}
		pick := func(q PickQuery) (model.Image, error) {
			return PickDBPhotoForDevice(db, model.SourceImmich, dev, q)
		}
		resp, err := RunDBPhotoFlow(req, db, pick, shaped)
		require.NoError(t, err)
		require.NoError(t, RecordServedWithCursor(db, dev.ID, "", resp.ImageIDs, resp.CursorID))
		return resp.ImageIDs
	}
	assert.Equal(t, []uint{a.ID, c.ID}, rotate())
	assert.Equal(t, []uint{b.ID}, rotate(), "B comes after A, though C filled the slot")
	assert.Equal(t, []uint{c.ID, a.ID}, rotate())
}

// The history keeps the newest 50 photos; the round keeps every one.
func TestRecordServed_PrunesHistoryNotTheRound(t *testing.T) {
	db := setupRotationDB(t)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	var ids []uint
	for i := 0; i < 60; i++ {
		img := mkTakenImage(t, db, string(rune('A'+i)), "landscape", nil)
		ids = append(ids, img.ID)
		require.NoError(t, RecordServed(db, dev.ID, "", []uint{img.ID}))
	}
	var history, round int64
	db.Model(&model.DeviceHistory{}).Where("device_id = ?", dev.ID).Count(&history)
	db.Model(&model.DeviceRoundImage{}).Where("device_id = ?", dev.ID).Count(&round)
	assert.EqualValues(t, historyKept+1, history)
	assert.EqualValues(t, 60, round)
	// Served again: one round row per photo
	require.NoError(t, RecordServed(db, dev.ID, "", ids[:1]))
	db.Model(&model.DeviceRoundImage{}).Where("device_id = ?", dev.ID).Count(&round)
	assert.EqualValues(t, 60, round)
}

func mkSourceImage(t *testing.T, db *gorm.DB, source, ext string, taken *time.Time) model.Image {
	t.Helper()
	img := model.Image{ExternalID: ext, Source: source, Status: "pending",
		Orientation: "landscape", PhotoTakenAt: taken}
	require.NoError(t, db.Create(&img).Error)
	return img
}

// One source's new round leaves the rounds of the others alone: past the 50
// photos of history, Immich still doesn't repeat after gallery starts over.
func TestRandomOrder_RoundsArePerSource(t *testing.T) {
	db := setupRotationDB(t)
	for i := 0; i < 60; i++ {
		mkSourceImage(t, db, model.SourceImmich, fmt.Sprintf("i%d", i), nil)
	}
	for i := 0; i < 3; i++ {
		mkSourceImage(t, db, model.SourceGallery, fmt.Sprintf("g%d", i), nil)
	}
	dev := mkRotationDevice(t, db, model.RotationRandom)

	shown := map[uint]bool{}
	for i := 0; i < 55; i++ {
		ids := serveFrom(t, db, dev, model.SourceImmich, "")
		require.False(t, shown[ids[0]])
		shown[ids[0]] = true
	}
	for i := 0; i < 4; i++ {
		serveFrom(t, db, dev, model.SourceGallery, "") // a new gallery round
	}
	for i := 0; i < 5; i++ {
		ids := serveFrom(t, db, dev, model.SourceImmich, "")
		assert.False(t, shown[ids[0]], "Immich repeated %d before its round ended", ids[0])
		shown[ids[0]] = true
	}
}

// Date order continues where it was, however many photos of other sources
// the frame showed in between.
func TestDateOrder_ContinuesAfterOtherSources(t *testing.T) {
	db := setupRotationDB(t)
	var dated []uint
	for i := 0; i < 5; i++ {
		img := mkSourceImage(t, db, model.SourceGallery, fmt.Sprintf("g%d", i),
			at(fmt.Sprintf("202%d-01-01T00:00:00Z", i)))
		dated = append(dated, img.ID)
	}
	for i := 0; i < 60; i++ {
		mkSourceImage(t, db, model.SourceImmich, fmt.Sprintf("i%d", i), nil)
	}
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)

	assert.Equal(t, []uint{dated[0]}, serveFrom(t, db, dev, model.SourceGallery, ""))
	assert.Equal(t, []uint{dated[1]}, serveFrom(t, db, dev, model.SourceGallery, ""))
	for i := 0; i < 60; i++ {
		serveFrom(t, db, dev, model.SourceImmich, "")
	}
	assert.Equal(t, []uint{dated[2]}, serveFrom(t, db, dev, model.SourceGallery, ""))
}

// Date order gets past more broken photos in a row than one request tries,
// instead of retrying the same ones on every fetch.
func TestDateOrder_GetsPastBrokenPhotos(t *testing.T) {
	db := setupRotationDB(t)
	broken := map[string]bool{}
	for i, ext := range []string{"b1", "b2", "b3", "b4"} {
		mkTakenImage(t, db, ext, "landscape", at(fmt.Sprintf("2020-0%d-01T00:00:00Z", i+1)))
		broken[ext] = true
	}
	good := mkTakenImage(t, db, "good", "landscape", at("2021-01-01T00:00:00Z"))
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)
	req := &imagesource.Request{Device: dev, Source: model.SourceImmich, Width: 800, Height: 480}
	pick := func(q PickQuery) (model.Image, error) { return PickDBPhotoForDevice(db, model.SourceImmich, dev, q) }

	var loaded []string
	_, err := RunDBPhotoFlow(req, db, pick, failingLoader(broken, &loaded))
	require.ErrorIs(t, err, errBrokenPhoto)
	resp, err := RunDBPhotoFlow(req, db, pick, failingLoader(broken, &loaded))
	require.NoError(t, err)
	assert.Equal(t, []uint{good.ID}, resp.ImageIDs)
	assert.Equal(t, []string{"b1", "b2", "b3", "b4", "good"}, loaded)
}
