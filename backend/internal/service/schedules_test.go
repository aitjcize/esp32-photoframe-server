package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

const morning, evening = "0a1b2c3d", "e4f5a6b7"

// forSchedule is the device as a request naming scheduleID sees it.
func forSchedule(t *testing.T, db *gorm.DB, dev *model.Device, scheduleID string) *model.Device {
	t.Helper()
	d := *dev
	ApplyScheduleBinding(db, &d, scheduleID)
	return &d
}

func inAlbum(t *testing.T, db *gorm.DB, album model.Album, imgs ...model.Image) {
	t.Helper()
	for _, img := range imgs {
		require.NoError(t, db.Create(&model.ImageAlbumMembership{ImageID: img.ID, AlbumID: album.ID}).Error)
	}
}

func bind(t *testing.T, db *gorm.DB, dev *model.Device, scheduleID, source, order string) {
	t.Helper()
	_, err := SetScheduleBinding(db, dev.ID, scheduleID, source, nil, order, nil, nil, nil, PageChoice{})
	require.NoError(t, err)
}

// Two photos go together as set for the schedule, else for the frame.
func TestScheduleBinding_Collage(t *testing.T) {
	db := setupRotationDB(t)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	set := func(collage *bool) {
		_, err := SetScheduleBinding(db, dev.ID, morning, model.SourceGallery, nil, "", collage, nil, nil, PageChoice{})
		require.NoError(t, err)
	}
	on := func(frame bool) bool {
		d := *dev
		d.EnableCollage = frame
		require.True(t, ApplyScheduleBinding(db, &d, morning))
		return d.EnableCollage
	}
	set(nil)
	assert.True(t, on(true))
	assert.False(t, on(false))
	for _, own := range []bool{true, false} {
		set(&own)
		set(nil) // An app that doesn't know of it
		assert.Equal(t, own, on(!own))
	}
}

// A bound schedule draws from its own albums in its own order; the frame and
// its other schedules keep the frame's settings.
func TestScheduleBinding_UsesItsSourceAlbumsAndOrder(t *testing.T) {
	db := setupRotationDB(t)
	trips, pets := mkAlbum(t, db, "trips"), mkAlbum(t, db, "pets")
	t1 := mkTakenImage(t, db, "t1", "landscape", at("2020-01-01T00:00:00Z"))
	t2 := mkTakenImage(t, db, "t2", "landscape", at("2021-01-01T00:00:00Z"))
	p1 := mkTakenImage(t, db, "p1", "landscape", at("2019-01-01T00:00:00Z"))
	inAlbum(t, db, trips, t1, t2)
	inAlbum(t, db, pets, p1)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	dev.Source = model.SourceImmich
	require.NoError(t, db.Create(&model.DeviceAlbumMapping{DeviceID: dev.ID, AlbumID: pets.ID}).Error)

	bind(t, db, dev, morning, model.SourceImmich, model.RotationNewestFirst)
	require.NoError(t, db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: dev.ID, ScheduleID: morning, AlbumID: trips.ID}).Error)

	m := forSchedule(t, db, dev, morning)
	assert.Equal(t, morning, m.ScheduleID)
	assert.Equal(t, []uint{t2.ID}, serve(t, db, m, ""))
	assert.Equal(t, []uint{t1.ID}, serve(t, db, m, ""))
	assert.Equal(t, []uint{t2.ID}, serve(t, db, m, ""), "wraps to the newest")

	for _, other := range []string{"", evening, "not-an-id", "0A1B2C3D"} {
		d := forSchedule(t, db, dev, other)
		assert.Equal(t, "", d.ScheduleID, "%q", other)
		assert.Equal(t, model.RotationRandom, d.RotationOrder)
		assert.Equal(t, []uint{p1.ID}, serve(t, db, d, ""), "%q: the frame's own album", other)
	}
}

// A schedule's random rounds don't use up the frame's, and the reverse.
func TestScheduleBinding_RoundsArePerSchedule(t *testing.T) {
	db := setupRotationDB(t)
	for _, ext := range []string{"a", "b", "c"} {
		mkTakenImage(t, db, ext, "landscape", nil)
	}
	dev := mkRotationDevice(t, db, model.RotationRandom)
	dev.Source = model.SourceImmich
	bind(t, db, dev, morning, model.SourceImmich, model.RotationRandom)

	first := serveOne(t, db, dev)
	scheduled := serveOne(t, db, forSchedule(t, db, dev, morning))
	round := func(scheduleID string) []uint {
		var ids []uint
		db.Model(&model.DeviceRoundImage{}).Where("device_id = ? AND schedule_id = ?", dev.ID, scheduleID).
			Pluck("image_id", &ids)
		return ids
	}
	assert.Equal(t, []uint{first}, round(""), "the schedule left the frame's round alone")
	assert.Equal(t, []uint{scheduled}, round(morning))
}

// Date order continues per schedule.
func TestScheduleBinding_DateCursorIsPerSchedule(t *testing.T) {
	db := setupRotationDB(t)
	old := mkTakenImage(t, db, "old", "landscape", at("2020-01-01T00:00:00Z"))
	mid := mkTakenImage(t, db, "mid", "landscape", at("2021-01-01T00:00:00Z"))
	dev := mkRotationDevice(t, db, model.RotationOldestFirst)
	dev.Source = model.SourceImmich
	bind(t, db, dev, morning, model.SourceImmich, model.RotationOldestFirst)

	assert.Equal(t, old.ID, serveOne(t, db, dev))
	assert.Equal(t, mid.ID, serveOne(t, db, dev))
	assert.Equal(t, old.ID, serveOne(t, db, forSchedule(t, db, dev, morning)), "starts from its own beginning")
	assert.Equal(t, old.ID, serveOne(t, db, dev), "the frame wraps on its own cursor")
}

func TestSetScheduleBinding_Validates(t *testing.T) {
	db := setupRotationDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	cal := model.Connection{Source: model.SourceGoogleCalendar, Name: "Me"}
	require.NoError(t, db.Create(&cal).Error)
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	require.NoError(t, db.Create(&home).Error)
	dev := mkRotationDevice(t, db, model.RotationRandom)

	for name, call := range map[string]func() error{
		"bad id": func() error {
			_, err := SetScheduleBinding(db, dev.ID, "XYZ", model.SourceGallery, nil, "", nil, nil, nil, PageChoice{})
			return err
		},
		"unknown source": func() error {
			_, err := SetScheduleBinding(db, dev.ID, morning, "flickr", nil, "", nil, nil, nil, PageChoice{})
			return err
		},
		"calendar is no photo source": func() error {
			_, err := SetScheduleBinding(db, dev.ID, morning, model.SourceGoogleCalendar, nil, "", nil, nil, nil, PageChoice{})
			return err
		},
		"bad order": func() error {
			_, err := SetScheduleBinding(db, dev.ID, morning, model.SourceGallery, nil, "sequential", nil, nil, nil, PageChoice{})
			return err
		},
		"connection of another source": func() error {
			_, err := SetScheduleBinding(db, dev.ID, morning, model.SourceImmich, &cal.ID, "", nil, nil, nil, PageChoice{})
			return err
		},
		"missing connection": func() error {
			_, err := SetScheduleBinding(db, dev.ID, morning, model.SourceImmich, ptrUint(999), "", nil, nil, nil, PageChoice{})
			return err
		},
	} {
		assert.ErrorIs(t, call(), ErrInvalidBinding, name)
	}
	var n int64
	db.Model(&model.DeviceScheduleBinding{}).Count(&n)
	assert.Zero(t, n, "nothing was stored")

	b, err := SetScheduleBinding(db, dev.ID, morning, model.SourceImmich, &home.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	assert.Equal(t, model.RotationRandom, b.RotationOrder, "the default order")
	require.NotNil(t, b.ImageConnectionID)

	// An update keeps the schedule's albums.
	album := mkAlbum(t, db, "trips")
	require.NoError(t, db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: dev.ID, ScheduleID: morning, AlbumID: album.ID}).Error)
	_, err = SetScheduleBinding(db, dev.ID, morning, model.SourceImmich, nil, model.RotationNewestFirst, nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	var got model.DeviceScheduleBinding
	require.NoError(t, db.Take(&got).Error)
	assert.Nil(t, got.ImageConnectionID)
	assert.Equal(t, model.RotationNewestFirst, got.RotationOrder)
	db.Model(&model.DeviceScheduleAlbumMapping{}).Count(&n)
	assert.EqualValues(t, 1, n)
}

// A new binding on the frame's own source starts with the frame's albums
// there, which the schedule was served until then; an update, or another
// source or connection, doesn't.
func TestSetScheduleBinding_SeedsTheFramesAlbums(t *testing.T) {
	db := setupRotationDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	require.NoError(t, db.Create(&home).Error)
	pets, trips := mkAlbum(t, db, "pets"), mkAlbum(t, db, "trips")
	dev := mkRotationDevice(t, db, model.RotationRandom)
	require.NoError(t, db.Model(dev).Updates(map[string]interface{}{
		"source": model.SourceImmich, "image_connection_id": nil}).Error)
	require.NoError(t, db.Create(&model.DeviceAlbumMapping{DeviceID: dev.ID, AlbumID: pets.ID}).Error)

	scheduleAlbums := func(id string) []uint {
		var ids []uint
		db.Model(&model.DeviceScheduleAlbumMapping{}).Where("schedule_id = ?", id).Pluck("album_id", &ids)
		return ids
	}

	_, err := SetScheduleBinding(db, dev.ID, morning, model.SourceImmich, nil, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	assert.Equal(t, []uint{pets.ID}, scheduleAlbums(morning), "the frame's selection")

	// An update keeps what the schedule has
	require.NoError(t, db.Where("schedule_id = ?", morning).Delete(&model.DeviceScheduleAlbumMapping{}).Error)
	require.NoError(t, db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: dev.ID, ScheduleID: morning, AlbumID: trips.ID}).Error)
	_, err = SetScheduleBinding(db, dev.ID, morning, model.SourceImmich, nil, model.RotationNewestFirst, nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	assert.Equal(t, []uint{trips.ID}, scheduleAlbums(morning))

	// Another source than the frame's starts empty
	_, err = SetScheduleBinding(db, dev.ID, evening, model.SourceGallery, nil, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	assert.Empty(t, scheduleAlbums(evening))

	// The frame is on every connection, so one of them gets the frame's
	// albums there (the page names the only connection there is)
	homePets := model.Album{Source: model.SourceImmich, ExternalID: "home-pets", Kind: model.AlbumKindReal,
		SyncEnabled: true, ConnectionID: &home.ID}
	require.NoError(t, db.Create(&homePets).Error)
	require.NoError(t, db.Create(&model.DeviceAlbumMapping{DeviceID: dev.ID, AlbumID: homePets.ID}).Error)
	const third, fourth = "11223344", "55667788"
	_, err = SetScheduleBinding(db, dev.ID, third, model.SourceImmich, &home.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	assert.Equal(t, []uint{homePets.ID}, scheduleAlbums(third))

	// A frame on one connection doesn't cover another
	other := model.Connection{Source: model.SourceImmich, Name: "Work"}
	require.NoError(t, db.Create(&other).Error)
	require.NoError(t, db.Model(dev).Update("image_connection_id", home.ID).Error)
	_, err = SetScheduleBinding(db, dev.ID, fourth, model.SourceImmich, &other.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	assert.Empty(t, scheduleAlbums(fourth))
}

// A schedule without a binding is served the frame's source, and nothing at
// all on a frame without one: never a source nobody picked.
func TestScheduleBinding_UnboundKeepsTheFramesSource(t *testing.T) {
	db := setupRotationDB(t)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	m := forSchedule(t, db, dev, morning)
	assert.Equal(t, "", m.Source)
	assert.Equal(t, "", m.ScheduleID)

	dev.Source = model.SourceImmich
	m = forSchedule(t, db, dev, morning)
	assert.Equal(t, model.SourceImmich, m.Source)
	assert.Equal(t, "", m.ScheduleID, "the frame's own rounds")
}

func countSchedule(db *gorm.DB, scheduleID string) (bindings, albums, rounds int64) {
	db.Model(&model.DeviceScheduleBinding{}).Where("schedule_id = ?", scheduleID).Count(&bindings)
	db.Model(&model.DeviceScheduleAlbumMapping{}).Where("schedule_id = ?", scheduleID).Count(&albums)
	db.Model(&model.DeviceRoundImage{}).Where("schedule_id = ?", scheduleID).Count(&rounds)
	return
}

func TestScheduleBinding_ClearAndPrune(t *testing.T) {
	db := setupRotationDB(t)
	img := mkTakenImage(t, db, "a", "landscape", nil)
	album := mkAlbum(t, db, "trips")
	dev := mkRotationDevice(t, db, model.RotationRandom)
	for _, id := range []string{morning, evening} {
		bind(t, db, dev, id, model.SourceImmich, "")
		require.NoError(t, db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: dev.ID, ScheduleID: id, AlbumID: album.ID}).Error)
		require.NoError(t, RecordServed(db, dev.ID, id, []uint{img.ID}))
	}
	require.NoError(t, RecordServed(db, dev.ID, "", []uint{img.ID}))

	// Configs that don't list the schedules prune nothing.
	for _, cfg := range []string{`{}`, `{"rotate_cron":["0 * *"]}`, `not json`, `{"rotate_schedules":null}`} {
		require.NoError(t, PruneScheduleBindings(db, dev.ID, cfg))
		b, _, _ := countSchedule(db, evening)
		assert.EqualValues(t, 1, b, cfg)
	}

	onlyMorning := `{"rotate_schedules":[{"id":"` + morning + `","cron":["0 * *"],"source":"url","url":""}]}`
	require.NoError(t, PruneScheduleBindings(db, dev.ID, onlyMorning))
	b, a, r := countSchedule(db, evening)
	assert.Zero(t, b+a+r, "the deleted schedule's binding, albums and round are gone")
	b, a, r = countSchedule(db, morning)
	assert.Equal(t, []int64{1, 1, 1}, []int64{b, a, r})

	_, err := SetScheduleBinding(db, dev.ID, morning, "", nil, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	b, a, r = countSchedule(db, morning)
	assert.Zero(t, b+a+r, "cleared with its albums and round")
	_, _, r = countSchedule(db, "")
	assert.EqualValues(t, 1, r, "the frame's own round stays")
}

// A schedule drawing from a connection or album holds up its removal like its
// frame would.
func TestScheduleBinding_CountsAsInUse(t *testing.T) {
	db := setupRotationDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	require.NoError(t, db.Create(&home).Error)
	work := model.Connection{Source: model.SourceImmich, Name: "Work"}
	require.NoError(t, db.Create(&work).Error)
	album := model.Album{Source: model.SourceImmich, ExternalID: "trips", ConnectionID: &work.ID, Kind: model.AlbumKindReal}
	require.NoError(t, db.Create(&album).Error)
	other := mkAlbum(t, db, "other")
	hall := mkRotationDevice(t, db, model.RotationRandom)
	study := mkRotationDevice(t, db, model.RotationRandom)

	_, err := SetScheduleBinding(db, hall.ID, morning, model.SourceImmich, &home.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	bind(t, db, study, evening, model.SourceImmich, "")
	require.NoError(t, db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: study.ID, ScheduleID: evening, AlbumID: album.ID}).Error)

	names := func(ds []model.Device, err error) []uint {
		require.NoError(t, err)
		var ids []uint
		for _, d := range ds {
			ids = append(ids, d.ID)
		}
		return ids
	}
	assert.Equal(t, []uint{hall.ID}, names(FramesUsingConnection(db, home)))
	assert.Equal(t, []uint{study.ID}, names(FramesUsingConnection(db, work)), "its album of that connection")
	assert.Equal(t, []uint{study.ID}, names(FramesUsingAlbums(db, []uint{album.ID})))
	assert.Empty(t, names(FramesUsingAlbums(db, []uint{other.ID})))

	// On another source the album selection is inert.
	bind(t, db, study, evening, model.SourceGallery, "")
	assert.Empty(t, names(FramesUsingAlbums(db, []uint{album.ID})))
	assert.Empty(t, names(FramesUsingConnection(db, work)))
}

// A connection's removal releases the retained bindings on it, not those on
// another connection of the same provider.
func TestReleaseRetained_OnlyWhatRefersToTheConnection(t *testing.T) {
	db := setupRotationDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	require.NoError(t, db.Create(&home).Error)
	work := model.Connection{Source: model.SourceImmich, Name: "Work"}
	require.NoError(t, db.Create(&work).Error)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	// Neither schedule is in the stored config any more: both retained
	require.NoError(t, db.Model(dev).Update("device_config", `{"rotate_schedules":[]}`).Error)
	_, err := SetScheduleBinding(db, dev.ID, morning, model.SourceImmich, &home.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	_, err = SetScheduleBinding(db, dev.ID, evening, model.SourceImmich, &work.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)

	users, err := FramesUsingConnection(db, home)
	require.NoError(t, err)
	assert.Empty(t, users)
	b, _, _ := countSchedule(db, morning)
	assert.Zero(t, b)
	b, _, _ = countSchedule(db, evening)
	assert.EqualValues(t, 1, b)
}

// A refused removal releases nothing: the retained binding of one frame
// stays while another frame draws from the connection or album.
func TestReleaseRetained_NotWhenTheRemovalIsRefused(t *testing.T) {
	db := setupRotationDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	require.NoError(t, db.Create(&home).Error)
	album := model.Album{Source: model.SourceImmich, ExternalID: "trips", ConnectionID: &home.ID, Kind: model.AlbumKindReal}
	require.NoError(t, db.Create(&album).Error)
	hall := mkRotationDevice(t, db, model.RotationRandom)
	require.NoError(t, db.Model(hall).Update("device_config", `{"rotate_schedules":[]}`).Error)
	_, err := SetScheduleBinding(db, hall.ID, morning, model.SourceImmich, &home.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: hall.ID, ScheduleID: morning, AlbumID: album.ID}).Error)
	study := mkRotationDevice(t, db, model.RotationRandom)
	_, err = SetScheduleBinding(db, study.ID, evening, model.SourceImmich, &home.ID, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.DeviceScheduleAlbumMapping{DeviceID: study.ID, ScheduleID: evening, AlbumID: album.ID}).Error)

	users, err := FramesUsingConnection(db, home)
	require.NoError(t, err)
	require.Len(t, users, 1)
	users, err = FramesUsingAlbums(db, []uint{album.ID})
	require.NoError(t, err)
	require.Len(t, users, 1)
	var n int64
	require.NoError(t, db.Model(&model.DeviceScheduleBinding{}).Where("device_id = ?", hall.ID).Count(&n).Error)
	assert.EqualValues(t, 1, n, "hall's retained binding stays")
}

// A schedule may fetch from this server only as a URL schedule at an image
// path that sends a credential (the server knows frames by their token), so
// one moved elsewhere lets go of the frame's source; when unsure, it stays.
func TestServerScheduleURLs(t *testing.T) {
	cfg := `{"rotate_schedules":[
		{"id":"a","cron":["0 * *"],"source":"url","url":"http://192.168.1.5:9607/image/immich","access_token":"ours"},
		{"id":"b","cron":["0 * *"],"source":"url","url":"http://ha.local:9607/image?token=ours"},
		{"id":"c","cron":["0 * *"],"source":"url","url":"http://other:9607/image","access_token":"theirs"},
		{"id":"d","cron":["0 * *"],"source":"url","url":"http://ha.local/dash.png","access_token":"ours"},
		{"id":"e","cron":["0 * *"],"url":"http://192.168.1.5:9607/image","access_token":"ours"},
		{"id":"f","cron":["0 * *"],"source":"url","url":"http://192.168.1.5:9607/image/immich","access_token":"ours"}]}`
	ours := func(t string) bool { return t == "ours" }
	assert.Equal(t, []string{"http://192.168.1.5:9607/image/immich", "http://ha.local:9607/image?token=ours"},
		ServerScheduleURLs(cfg, ours))
	assert.Empty(t, ServerScheduleURLs(`{"image_url":"http://srv/image","access_token":"ours"}`, ours))
}

func TestMayFetchHere(t *testing.T) {
	for _, tc := range []struct {
		s    scheduleSource
		want bool
	}{
		{scheduleSource{Source: "url"}, true}, // the frame's own URL
		{scheduleSource{Source: "url", URL: "http://srv:9607/image/immich", AccessToken: "t"}, true},
		{scheduleSource{Source: "url", URL: "http://srv/image", HeaderValue: "Bearer t"}, true},
		{scheduleSource{Source: "url", URL: "http://srv/image?token=t"}, true},
		{scheduleSource{Source: "url", URL: "https://other.example/image"}, false},
		{scheduleSource{Source: "url", URL: "http://ha.local/dash.png", AccessToken: "t"}, false},
		{scheduleSource{URL: "http://srv/image", AccessToken: "t"}, false}, // storage, the default
		{scheduleSource{Source: "storage", URL: "http://srv/image", AccessToken: "t"}, false},
	} {
		assert.Equal(t, tc.want, tc.s.mayFetchHere(), "%+v", tc.s)
	}

	db := setupRotationDB(t)
	dev := &model.Device{Host: "frame.local", Source: model.SourceImmich}
	require.NoError(t, db.Create(dev).Error)
	ours := `{"rotate_schedules":[{"id":"` + morning + `","cron":["0 * *"],"source":"url",` +
		`"url":"http://srv/image","access_token":"t"}]}`
	require.NoError(t, PruneForFrameConfig(db, dev.ID, ours))
	var got model.Device
	require.NoError(t, db.First(&got, dev.ID).Error)
	assert.Equal(t, model.SourceImmich, got.Source)
	for _, cfg := range []string{
		`{"rotate_schedules":[{"id":"` + morning + `","cron":["0 * *"],"source":"url","url":"https://other.example/image"}]}`,
		`{"rotate_schedules":[{"id":"` + morning + `","cron":["0 * *"]}]}`,
	} {
		require.NoError(t, db.Model(dev).Update("source", model.SourceImmich).Error)
		require.NoError(t, PruneForFrameConfig(db, dev.ID, cfg))
		require.NoError(t, db.First(&got, dev.ID).Error)
		assert.Empty(t, got.Source, cfg)
	}
}

func TestScheduleBinding_HasItsOwnAIPrompt(t *testing.T) {
	db := setupRotationDB(t)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	dev.AIProvider, dev.AIModel, dev.AIPrompt = "openai", "gpt-image-2.6-flare", "a fox"
	ai := func(id string) ScheduleAI {
		d := forSchedule(t, db, dev, id)
		return ScheduleAI{d.AIProvider, d.AIModel, d.AIPrompt}
	}
	set := func(id string, ai *ScheduleAI) (*model.DeviceScheduleBinding, error) {
		return SetScheduleBinding(db, dev.ID, id, model.SourceAIGeneration, nil, "", nil, ai, nil, PageChoice{})
	}
	usual := ScheduleAI{"openai", "gpt-image-2.6-flare", "a fox"}

	_, err := set(morning, nil)
	require.NoError(t, err)
	assert.Equal(t, usual, ai(morning), "none of its own: the frame's")

	b, err := set(morning, &ScheduleAI{Provider: "google", Prompt: " a lighthouse "})
	require.NoError(t, err)
	own := ScheduleAI{"google", DefaultGeminiModel, "a lighthouse"}
	assert.Equal(t, own, ScheduleAI{b.AIProvider, b.AIModel, b.AIPrompt})
	assert.Equal(t, own, ai(morning))
	_, err = set(evening, nil)
	require.NoError(t, err)
	assert.Equal(t, usual, ai(evening), "the other schedule keeps the frame's")

	// A client that doesn't know of them, or another source, keeps them
	bind(t, db, dev, morning, model.SourceFractal, "")
	b, err = set(morning, nil)
	require.NoError(t, err)
	assert.Equal(t, "a lighthouse", b.AIPrompt)
	assert.Equal(t, own, ai(morning))

	_, err = set(morning, &ScheduleAI{Provider: "acme", Prompt: "a boat"})
	assert.ErrorIs(t, err, ErrInvalidBinding)
	assert.Equal(t, own, ai(morning), "a refused one changes nothing")

	_, err = set(morning, &ScheduleAI{Provider: "google", Prompt: " "})
	require.NoError(t, err)
	assert.Equal(t, usual, ai(morning), "cleared: the frame's again")
}

func TestScheduleHasItsOwnAddresses(t *testing.T) {
	db := setupRotationDB(t)
	dev := mkRotationDevice(t, db, model.RotationRandom)
	dev.ImageURLs = model.URLList{"http://usual/a.jpg"}
	urls := func(id string) model.URLList { return forSchedule(t, db, dev, id).ImageURLs }
	set := func(id string, urls *[]string) (*model.DeviceScheduleBinding, error) {
		return SetScheduleBinding(db, dev.ID, id, model.SourceURLProxy, nil, "", nil, nil, urls, PageChoice{})
	}

	_, err := set(morning, nil)
	require.NoError(t, err)
	assert.Equal(t, dev.ImageURLs, urls(morning), "none of its own: the frame's")

	own := model.URLList{"https://own/b.jpg", "http://own/c.jpg"}
	b, err := set(morning, &[]string{" https://own/b.jpg ", "", "http://own/c.jpg", "https://own/b.jpg"})
	require.NoError(t, err)
	assert.Equal(t, own, b.ImageURLs)
	assert.Equal(t, own, urls(morning))
	_, err = set(evening, nil)
	require.NoError(t, err)
	assert.Equal(t, dev.ImageURLs, urls(evening), "the other schedule keeps the frame's")

	// A client that doesn't know of them, or another source, keeps them
	bind(t, db, dev, morning, model.SourceFractal, "")
	b, err = set(morning, nil)
	require.NoError(t, err)
	assert.Equal(t, own, b.ImageURLs)

	for _, bad := range []string{"cam/x.jpg", "file:///etc/passwd", "http://"} {
		_, err = set(morning, &[]string{bad})
		assert.ErrorIs(t, err, ErrInvalidBinding, bad)
	}
	assert.Equal(t, own, urls(morning), "a refused one changes nothing")

	_, err = set(morning, &[]string{})
	require.NoError(t, err)
	assert.Equal(t, dev.ImageURLs, urls(morning), "cleared: the frame's again")
}
