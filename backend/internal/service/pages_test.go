package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

func value(entity string) model.PageItem {
	return model.PageItem{Zone: widget.ZoneCards, Widget: widget.HAValue, Settings: map[string]any{"entity": entity}}
}

func ref[T any](v T) *T { return &v }

func TestSavePageChecksIt(t *testing.T) {
	db := setupGoogleDB(t)
	dev := &model.Device{Name: "Hall"}
	require.NoError(t, db.Create(dev).Error)
	save := func(name, layout string, items ...model.PageItem) error {
		_, err := SavePage(db, dev.ID, 0, name, layout, items)
		return err
	}
	wide := value("sensor.a")
	wide.Size = widget.CardWide
	extra := value("sensor.a")
	extra.Settings["other"] = "x"
	require.NoError(t, save("Morning", widget.LayoutDashboard, wide, extra))
	pages, err := PagesFor(db, dev.ID)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"entity": "sensor.a"}, pages[0].Items[1].Settings, "only its own settings")

	for want, err := range map[string]error{
		"name":            save(" ", widget.LayoutDashboard),
		"up to 60":        save(strings.Repeat("a", 61), widget.LayoutDashboard),
		"unknown layout":  save("a", "grid"),
		"no widget":       save("a", widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: "ada/clock"}),
		"can't be shown":  save("a", widget.LayoutPanel, model.PageItem{Zone: widget.ZoneBody, Widget: widget.HACamera, Settings: map[string]any{"entity": "camera.a"}}),
		"no zone":         save("a", widget.LayoutDashboard, model.PageItem{Zone: widget.ZoneBody, Widget: widget.Date}),
		"missing":         save("a", widget.LayoutDashboard, value("")),
		"not an entity":   save("a", widget.LayoutDashboard, value("../config")),
		"is not a camera": save("a", widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: widget.HACamera, Settings: map[string]any{"entity": "sensor.a"}}),
		"card size":       save("a", widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: widget.Date, Size: "huge"}),
	} {
		require.ErrorIs(t, err, ErrInvalidPage, want)
		assert.ErrorContains(t, err, want)
	}
	for len(pages) < maxPages {
		require.NoError(t, save("Another", widget.LayoutDashboard))
		pages, _ = PagesFor(db, dev.ID)
	}
	assert.ErrorContains(t, save("One more", widget.LayoutDashboard), "up to 20")

	_, err = CheckedPage(widget.LayoutDashboard, []model.PageItem{value("")}, true)
	assert.NoError(t, err, "a preview while it is being made")
	none := model.PageItem{Zone: widget.ZoneCards, Widget: widget.HAValues, Settings: map[string]any{"entities": []any{}}}
	_, err = CheckedPage(widget.LayoutDashboard, []model.PageItem{none}, true)
	assert.NoError(t, err, "also with the last entity taken out")
	_, err = CheckedPage(widget.LayoutDashboard, []model.PageItem{none}, false)
	assert.ErrorIs(t, err, ErrInvalidPage)
}

func TestPageOf(t *testing.T) {
	db := setupGoogleDB(t)
	dev := &model.Device{Name: "Hall", ShowDate: true, Source: model.SourceGallery}
	require.NoError(t, db.Create(dev).Error)
	other := &model.Device{Name: "Study"}
	require.NoError(t, db.Create(other).Error)
	page, err := SavePage(db, dev.ID, 0, "Morning", widget.LayoutDashboard, []model.PageItem{value("sensor.a")})
	require.NoError(t, err)

	shown := func(d *model.Device, schedule string) string {
		var now model.Device
		require.NoError(t, db.First(&now, d.ID).Error)
		return PageOf(db, forSchedule(t, db, &now, schedule)).Layout
	}
	assert.Equal(t, widget.LayoutOverlay, shown(dev, ""))

	// On one schedule only, with the frame's own photos and albums
	b, err := SetSchedulePage(db, dev.ID, "00000001", &page.ID)
	require.NoError(t, err)
	assert.Equal(t, page.ID, *b.PageID)
	assert.Equal(t, widget.LayoutDashboard, shown(dev, "00000001"))
	assert.Equal(t, widget.LayoutOverlay, shown(dev, "00000002"))
	bound := forSchedule(t, db, dev, "00000001")
	assert.Equal(t, model.SourceGallery, bound.Source)
	assert.Empty(t, bound.ScheduleID, "no albums or rounds of its own")

	// As the frame's, but for a schedule on the standard one
	require.NoError(t, SetFramePage(db, dev.ID, PageChoice{Set: true, ID: &page.ID}))
	_, err = SetSchedulePage(db, dev.ID, "00000002", ref(uint(0)))
	require.NoError(t, err)
	assert.Equal(t, widget.LayoutDashboard, shown(dev, ""))
	assert.Equal(t, widget.LayoutOverlay, shown(dev, "00000002"))

	// Never another frame's
	assert.ErrorIs(t, SetFramePage(db, other.ID, PageChoice{Set: true, ID: &page.ID}), ErrPageNotFound)
	_, err = SetSchedulePage(db, other.ID, "00000001", &page.ID)
	assert.ErrorIs(t, err, ErrPageNotFound)
	_, err = SavePage(db, other.ID, page.ID, "Mine", widget.LayoutDashboard, nil)
	assert.ErrorIs(t, err, ErrPageNotFound)
	assert.ErrorIs(t, DeletePage(db, other.ID, page.ID), ErrPageNotFound)

	// Without it, all is as it was before
	require.NoError(t, DeletePage(db, dev.ID, page.ID))
	assert.Equal(t, widget.LayoutOverlay, shown(dev, ""))
	bindings, _, _ := countSchedule(db, "00000001")
	assert.Zero(t, bindings, "it had only the page")
	bindings, _, _ = countSchedule(db, "00000002")
	assert.EqualValues(t, 1, bindings)

	// One that is broken or gone shows the photos
	stale := *dev
	stale.PageID = &page.ID
	assert.Equal(t, widget.LayoutOverlay, PageOf(db, &stale).Layout)
	require.NoError(t, db.Create(&model.FramePage{ID: 99, DeviceID: dev.ID, Name: "Old", Layout: "gone"}).Error)
	stale.PageID = ref(uint(99))
	assert.Equal(t, widget.LayoutOverlay, PageOf(db, &stale).Layout)
}

// A schedule's page and its photo source are changed one without the other.
func TestSchedulePageAndSource(t *testing.T) {
	db := setupGoogleDB(t)
	album := model.Album{Source: model.SourceGallery, ExternalID: "a", Name: "A"}
	require.NoError(t, db.Create(&album).Error)
	dev := &model.Device{Name: "Hall", Source: model.SourceGallery}
	require.NoError(t, db.Create(dev).Error)
	require.NoError(t, db.Create(&model.DeviceAlbumMapping{DeviceID: dev.ID, AlbumID: album.ID}).Error)
	page, err := SavePage(db, dev.ID, 0, "Panel", widget.LayoutPanel, nil)
	require.NoError(t, err)
	const id = "00000001"
	source := func(s string) *model.DeviceScheduleBinding {
		b, err := SetScheduleBinding(db, dev.ID, id, s, nil, "", nil, nil)
		require.NoError(t, err)
		return b
	}

	_, err = SetSchedulePage(db, dev.ID, id, &page.ID)
	require.NoError(t, err)
	b := source(model.SourceGallery)
	assert.Equal(t, page.ID, *b.PageID)
	_, albums, _ := countSchedule(db, id)
	assert.EqualValues(t, 1, albums, "its first source still starts with the frame's albums")

	b = source("")
	require.NotNil(t, b, "still has its page")
	assert.Equal(t, page.ID, *b.PageID)
	assert.Empty(t, b.Source)
	_, albums, _ = countSchedule(db, id)
	assert.Zero(t, albums)

	source(model.SourceFractal)
	b, err = SetSchedulePage(db, dev.ID, id, nil)
	require.NoError(t, err)
	assert.Equal(t, model.SourceFractal, b.Source)
	assert.Nil(t, b.PageID)
	assert.Nil(t, source(""))
	b, err = SetSchedulePage(db, dev.ID, id, nil)
	require.NoError(t, err)
	assert.Nil(t, b)
}

func TestPageKeepsItsCalendarAccount(t *testing.T) {
	db := setupGoogleDB(t)
	conn := model.Connection{Source: model.SourceGoogleCalendar, Name: "Family"}
	require.NoError(t, db.Create(&conn).Error)
	dev := &model.Device{Name: "Hall"}
	require.NoError(t, db.Create(dev).Error)
	// As it comes in a request
	var item model.PageItem
	in, _ := json.Marshal(map[string]any{"zone": "cards", "widget": widget.Calendar,
		"settings": map[string]any{"calendar": map[string]any{"id": "x", "connection_id": conn.ID}}})
	require.NoError(t, json.Unmarshal(in, &item))
	page, err := SavePage(db, dev.ID, 0, "Day", widget.LayoutDashboard, []model.PageItem{item})
	require.NoError(t, err)

	using, err := FramesUsingConnection(db, conn)
	require.NoError(t, err)
	assert.Empty(t, using, "no schedule shows it")
	_, err = SetSchedulePage(db, dev.ID, "00000001", &page.ID)
	require.NoError(t, err)
	using, err = FramesUsingConnection(db, conn)
	require.NoError(t, err)
	assert.Len(t, using, 1)

	// Now a schedule with pictures from the frame's storage, which only keeps
	// its page
	require.NoError(t, db.Model(dev).Update("device_config",
		`{"rotate_schedules":[{"id":"00000001","source":"storage"}]}`).Error)
	using, err = FramesUsingConnection(db, conn)
	require.NoError(t, err)
	assert.Empty(t, using)
	require.NoError(t, db.Model(dev).Update("page_id", page.ID).Error)
	using, err = FramesUsingConnection(db, conn)
	require.NoError(t, err)
	assert.Len(t, using, 1, "the frame's own page")
}

// A schedule with only a page still needs the frame's own source.
func TestSchedulePageLeavesTheFramesSourceInUse(t *testing.T) {
	db := setupGoogleDB(t)
	conn := model.Connection{Source: model.SourceImmich, Name: "Home"}
	require.NoError(t, db.Create(&conn).Error)
	dev := &model.Device{Name: "Hall", Source: model.SourceImmich, ImageConnectionID: &conn.ID,
		DeviceConfig: `{"rotate_schedules":[{"id":"00000001","source":"url","url":"http://server/image","access_token":"x"}]}`}
	require.NoError(t, db.Create(dev).Error)
	_, err := SetSchedulePage(db, dev.ID, "00000001", ref(uint(0)))
	require.NoError(t, err)
	using, err := FramesUsingConnection(db, conn)
	require.NoError(t, err)
	assert.Len(t, using, 1)
}

func TestPushPage(t *testing.T) {
	requireCLI(t)
	painter := widget.NewPainter()
	defer painter.Close()
	s, db := pushService(t, painter)
	s.pictures = NewFramePictures(t.TempDir())
	frame := newPushFrame(t, `{"width":800,"height":480,"display_type":"spectra6","version":"2.28.0"}`)
	dev := &model.Device{Name: "Hall", Host: strings.TrimPrefix(frame.srv.URL, "http://"), Width: 800, Height: 480}
	require.NoError(t, db.Create(dev).Error)
	day, err := SavePage(db, dev.ID, 0, "Day", widget.LayoutDashboard, []model.PageItem{{Zone: "cards", Widget: widget.Date}})
	require.NoError(t, err)
	panel, err := SavePage(db, dev.ID, 0, "Panel", widget.LayoutPanel, nil)
	require.NoError(t, err)

	require.NoError(t, s.PushPage(context.Background(), dev.ID, day.ID))
	assert.Len(t, frame.pushed(), 1)
	assert.NotEmpty(t, s.LargePicturePath(dev.ID))
	assert.ErrorIs(t, s.PushPage(context.Background(), dev.ID, panel.ID), ErrInvalidPage)
	assert.ErrorIs(t, s.PushPage(context.Background(), dev.ID, 99), ErrPageNotFound)
	assert.ErrorIs(t, s.PushPage(context.Background(), 99, day.ID), ErrDeviceNotFound)

	// A photo sent to it is shown all the same
	require.NoError(t, SetFramePage(db, dev.ID, PageChoice{Set: true, ID: &day.ID}))
	require.NoError(t, s.PushToDevice(context.Background(), dev.ID, writePNG(t, 80, 48), PhotoTaken{}))
	require.Len(t, frame.pushed(), 2)
	assert.NotEqual(t, frame.pushed()[0], frame.pushed()[1])
}
