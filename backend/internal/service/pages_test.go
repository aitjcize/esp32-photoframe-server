package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant/hatest"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

func value(entity string) model.PageItem {
	return model.PageItem{Zone: widget.ZoneCards, Widget: widget.HAValue, Settings: map[string]any{"entity": entity}}
}

func ref[T any](v T) *T { return &v }

func photoItem(zone string, choice map[string]any) model.PageItem {
	return model.PageItem{Zone: zone, Widget: widget.Photo, Settings: map[string]any{"photos": choice}}
}

// fromJSON is an item as it comes in a request.
func fromJSON(t *testing.T, item model.PageItem) model.PageItem {
	t.Helper()
	var out model.PageItem
	require.NoError(t, asJSON(item, &out))
	return out
}

func TestSavePageChecksIt(t *testing.T) {
	db := setupGoogleDB(t)
	save := func(name, layout string, items ...model.PageItem) error {
		_, err := SavePage(db, 0, name, layout, "", nil, items)
		return err
	}
	wide := value("sensor.a")
	wide.Size, wide.Color, wide.ID = widget.CardWide, widget.Red, "big"
	extra := value("sensor.a")
	extra.Settings["other"], extra.Settings["title"] = "x", "Attic"
	require.NoError(t, save("Morning", widget.LayoutDashboard, wide, extra))
	pages, err := Pages(db)
	require.NoError(t, err)
	items := pages[0].Items
	assert.Equal(t, map[string]any{"title": "Attic"}, items[1].Settings, "how it looks, not what each frame shows there")
	assert.Equal(t, "big", items[0].ID)
	assert.Regexp(t, "^[a-z0-9]{8}$", items[1].ID)
	assert.Equal(t, widget.Red, WidgetPage(&pages[0]).Items[0].Color)

	for want, err := range map[string]error{
		"name":           save(" ", widget.LayoutDashboard),
		"up to 60":       save(strings.Repeat("a", 61), widget.LayoutDashboard),
		"unknown layout": save("a", "grid"),
		"no widget":      save("a", widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: "ada/clock"}),
		"can't be shown": save("a", widget.LayoutPanel, model.PageItem{Zone: widget.ZoneBody, Widget: widget.HACamera}),
		"no zone":        save("a", widget.LayoutDashboard, model.PageItem{Zone: widget.ZoneBody, Widget: widget.Date}),
		"card size":      save("a", widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: widget.Date, Size: "huge"}),
		"needs a photo":  save("a", widget.LayoutPanel),
		"id of its own":  save("a", widget.LayoutDashboard, wide, wide),
	} {
		require.ErrorIs(t, err, ErrInvalidPage, want)
		assert.ErrorContains(t, err, want)
	}
	bad := wide
	bad.ID = "a b"
	assert.ErrorIs(t, save("a", widget.LayoutDashboard, bad), ErrInvalidPage)
	for len(pages) < maxPages {
		require.NoError(t, save("Another", widget.LayoutDashboard))
		pages, _ = Pages(db)
	}
	assert.ErrorContains(t, save("One more", widget.LayoutDashboard), "up to 100")

	// A preview while it is being made
	none := model.PageItem{Zone: widget.ZoneCards, Widget: widget.HAValues, Settings: map[string]any{"entities": []any{}}}
	_, err = CheckedPage(db, widget.LayoutDashboard, "", nil, []model.PageItem{value(""), none})
	assert.NoError(t, err)
	_, err = CheckedPage(db, widget.LayoutPanel, "", nil, nil)
	assert.NoError(t, err)
}

func namedPage(t *testing.T, db *gorm.DB, layout string, items ...model.PageItem) *model.Page {
	t.Helper()
	for i := range items {
		items[i].ID = string(rune('a' + i))
	}
	page, err := SavePage(db, 0, "Day", layout, "", nil, items)
	require.NoError(t, err)
	return page
}

// What a frame has on a page is checked, and stored as far as it differs.
func TestSpots(t *testing.T) {
	db := setupGoogleDB(t)
	date := model.PageItem{Zone: "cards", Widget: widget.Date, Settings: map[string]any{"format": "2006-01-02"}}
	page := namedPage(t, db, widget.LayoutDashboard, value(""), date)
	entity := func(id string) map[string]any { return map[string]any{"entity": id} }
	a := model.Spot{Settings: entity("sensor.a")}

	spots, err := checkedSpots(db, page, map[string]model.Spot{
		"a": {Widget: widget.HAValue, Settings: map[string]any{"entity": "sensor.a", "other": 1}}, "gone": a})
	require.NoError(t, err)
	assert.Equal(t, map[string]model.Spot{"a": a}, spots)
	shown, whole := SetUp(page, spots)
	assert.True(t, whole)
	assert.Equal(t, entity("sensor.a"), shown.Items[0].Settings)
	assert.Equal(t, "2006-01-02", shown.Items[1].Settings["format"], "the page's")

	// Another widget in a spot, or none, and a setting of the page cleared
	spots, err = checkedSpots(db, page, map[string]model.Spot{
		"a": {Widget: widget.HAChart, Settings: entity("sensor.b")}, "b": {Settings: map[string]any{"format": ""}}})
	require.NoError(t, err)
	shown, _ = SetUp(page, spots)
	assert.Equal(t, widget.HAChart, shown.Items[0].Widget)
	assert.Empty(t, shown.Items[1].Settings["format"])
	spots, err = checkedSpots(db, page, map[string]model.Spot{"a": {Widget: model.NoWidget, Settings: entity("x")}})
	require.NoError(t, err)
	shown, whole = SetUp(page, spots)
	assert.True(t, whole)
	assert.Len(t, shown.Items, 1)

	for want, spot := range map[string]model.Spot{
		"missing":        {},
		"not an entity":  {Settings: entity("../config")},
		"ada/clock":      {Widget: "ada/clock"},
		"can't be shown": {Widget: widget.PhotoDate},
	} {
		_, err := checkedSpots(db, page, map[string]model.Spot{"a": spot})
		require.ErrorIs(t, err, ErrInvalidPage, want)
		assert.ErrorContains(t, err, want)
	}
	photo := namedPage(t, db, widget.LayoutPanel, photoItem("photo", nil))
	for _, w := range []string{model.NoWidget, widget.Date} {
		_, err = checkedSpots(db, photo, map[string]model.Spot{"a": {Widget: w}})
		assert.ErrorIs(t, err, ErrInvalidPage, "the photo stays")
	}

	// The page has changed since: what can't be shown is left out, or the
	// page's own is shown
	shown, whole = SetUp(page, nil)
	assert.False(t, whole)
	assert.Len(t, shown.Items, 1)
	shown, _ = SetUp(page, map[string]model.Spot{"a": a, "b": {Widget: "ada/clock"}})
	assert.Equal(t, widget.Date, shown.Items[1].Widget)
}

func TestPhotoChoice(t *testing.T) {
	db := setupGoogleDB(t)
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	require.NoError(t, db.Create(&home).Error)
	album := model.Album{Source: model.SourceImmich, ExternalID: "a", Name: "A", ConnectionID: &home.ID}
	require.NoError(t, db.Create(&album).Error)
	check := func(choice map[string]any, unfinished bool) (map[string]any, error) {
		item, err := checkedItem(db, widget.LayoutPanel, fromJSON(t, photoItem(widget.ZonePhoto, choice)), unfinished)
		photos, _ := item.Settings["photos"].(map[string]any)
		return photos, err
	}
	got, err := check(map[string]any{"source": "immich", "connection_id": home.ID, "album_ids": []uint{album.ID, album.ID},
		"ai_prompt": "a cat", "image_urls": []string{"http://a/b"}, "other": 1}, false)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"source": "immich", "connection_id": float64(home.ID),
		"album_ids": []any{float64(album.ID)}, "rotation_order": "random"}, got, "only what the source uses")
	got, err = check(map[string]any{"source": "ai_generation", "ai_provider": "openai", "ai_prompt": " a cat "}, false)
	require.NoError(t, err)
	assert.Equal(t, "a cat", got["ai_prompt"])
	assert.Equal(t, DefaultOpenAIModel, got["ai_model"])

	for want, choice := range map[string]map[string]any{
		"missing":              {"source": ""},
		"unknown source":       {"source": "page"},
		"connection 99":        {"source": "immich", "connection_id": 99},
		"not of this source":   {"source": "gallery", "album_ids": []uint{album.ID}},
		"rotation_order":       {"source": "gallery", "rotation_order": "sideways"},
		"enter a prompt":       {"source": "ai_generation"},
		"enter a web address":  {"source": "url_proxy"},
		"not an http:// or ht": {"source": "url_proxy", "image_urls": []string{"file:///etc/passwd"}},
		"is not valid":         {"source": "gallery", "album_ids": "all"},
	} {
		_, err := check(choice, false)
		require.ErrorIs(t, err, ErrInvalidPage, want)
		assert.ErrorContains(t, err, want)
	}
	for _, source := range []string{"", "ai_generation", "url_proxy"} {
		_, err := check(map[string]any{"source": source}, true)
		assert.NoError(t, err, "%q while it is being chosen", source)
	}
}

// Any frame can show any page, as its source or that of a schedule, each with
// its own on it.
func TestPageAsSource(t *testing.T) {
	db := setupGoogleDB(t)
	page := namedPage(t, db, widget.LayoutDashboard, value(""))
	study := &model.Device{Name: "Study", Source: model.SourceGallery}
	hall := &model.Device{Name: "Hall"}
	require.NoError(t, db.Create(hall).Error)
	require.NoError(t, db.Create(study).Error)
	on := func(entity string) *map[string]model.Spot {
		return &map[string]model.Spot{"a": {Settings: map[string]any{"entity": entity}}}
	}
	bind := func(source string, page *uint, spots *map[string]model.Spot) (*model.DeviceScheduleBinding, error) {
		return SetScheduleBinding(db, study.ID, "00000001", source, nil, "", nil, nil, nil, PageChoice{page, spots})
	}
	showing := func() []string {
		frames, err := FramesShowingPage(db, page.ID)
		require.NoError(t, err)
		return (&InUseError{Devices: frames}).DeviceNames()
	}
	entityOn := func(d *model.Device) any {
		shown, err := PageToShow(db, d)
		require.NoError(t, err)
		require.Len(t, shown.Items, 1)
		return shown.Items[0].Settings["entity"]
	}
	_, err := SetDevicePage(db, hall.ID, model.SourcePage, PageChoice{})
	assert.ErrorIs(t, err, ErrInvalidPage)
	_, err = SetDevicePage(db, hall.ID, model.SourcePage, PageChoice{ID: &page.ID, Spots: on("")})
	assert.ErrorContains(t, err, "missing")
	id, err := SetDevicePage(db, hall.ID, model.SourcePage, PageChoice{ID: &page.ID, Spots: on("sensor.hall")})
	require.NoError(t, err)
	assert.Equal(t, page.ID, *id)
	require.NoError(t, db.Model(hall).Update("source", model.SourcePage).Error)
	require.NoError(t, db.First(hall, hall.ID).Error)
	assert.Equal(t, "sensor.hall", entityOn(hall))

	_, err = bind(model.SourcePage, nil, nil)
	assert.ErrorIs(t, err, ErrInvalidPage)
	_, err = bind(model.SourcePage, ref(uint(99)), nil)
	assert.ErrorIs(t, err, ErrPageNotFound)
	bindings, _, _ := countSchedule(db, "00000001")
	assert.Zero(t, bindings, "nothing changed")
	b, err := bind(model.SourcePage, &page.ID, on("sensor.study"))
	require.NoError(t, err)
	assert.Equal(t, page.ID, *b.PageID)
	assert.Equal(t, []string{"Hall", "Study"}, showing())
	assert.Equal(t, "sensor.study", entityOn(forSchedule(t, db, study, "00000001")))
	assert.Equal(t, "sensor.hall", entityOn(hall), "as it was")
	assert.Equal(t, model.SourceGallery, forSchedule(t, db, study, "00000002").Source)

	// Kept while another source is shown
	b, err = bind(model.SourceFractal, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, page.ID, *b.PageID)
	assert.Equal(t, []string{"Hall"}, showing())
	_, err = bind(model.SourcePage, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "sensor.study", entityOn(forSchedule(t, db, study, "00000001")))
	setups, err := PageSetupsFor(db, []uint{hall.ID, study.ID})
	require.NoError(t, err)
	assert.Equal(t, "00000001", setups[study.ID][0].ScheduleID)
	assert.Len(t, setups[hall.ID], 1)

	// A widget added to the page later is left out until the frame has what it
	// needs
	unfinished, err := Unfinished(db, page, *study)
	require.NoError(t, err)
	assert.False(t, unfinished)
	more, err := SavePage(db, page.ID, "Day", page.Layout, "", nil, append(page.Items, value("")))
	require.NoError(t, err)
	unfinished, err = Unfinished(db, more, *study)
	require.NoError(t, err)
	assert.True(t, unfinished)
	assert.Equal(t, "sensor.hall", entityOn(hall))

	var inUse *InUseError
	require.ErrorAs(t, DeletePage(db, page.ID), &inUse)
	assert.Equal(t, []string{"Hall", "Study"}, inUse.DeviceNames())
	_, err = bind(model.SourceFractal, nil, nil)
	require.NoError(t, err)
	require.NoError(t, db.Model(hall).Update("source", model.SourceGallery).Error)
	require.NoError(t, DeletePage(db, page.ID))
	assert.ErrorIs(t, DeletePage(db, page.ID), ErrPageNotFound)
	_, err = PageToShow(db, &model.Device{Source: model.SourcePage})
	assert.ErrorIs(t, err, ErrPageNotFound)

	// A schedule that shows the frame's own storage only remembers its page
	page = namedPage(t, db, widget.LayoutDashboard)
	_, err = bind(model.SourcePage, &page.ID, nil)
	require.NoError(t, err)
	require.NoError(t, db.Model(study).Update("device_config",
		`{"rotate_schedules":[{"id":"00000001","source":"storage"}]}`).Error)
	assert.Empty(t, showing())
	_, err = bind("", nil, nil)
	require.NoError(t, err)
	setups, _ = PageSetupsFor(db, []uint{study.ID})
	assert.Empty(t, setups)
}

// What a frame has on the page it shows can't be removed.
func TestFramesKeepWhatIsOnTheirPage(t *testing.T) {
	db := setupGoogleDB(t)
	family := model.Connection{Source: model.SourceGoogleCalendar, Name: "Family"}
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	work := model.Connection{Source: model.SourceImmich, Name: "Work"}
	for _, c := range []*model.Connection{&family, &home, &work} {
		require.NoError(t, db.Create(c).Error)
	}
	trips := model.Album{Source: model.SourceImmich, ExternalID: "a", Name: "Trips", ConnectionID: &home.ID}
	require.NoError(t, db.Create(&trips).Error)
	page := namedPage(t, db, widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: widget.Calendar}, photoItem("cards", nil))
	var spots map[string]model.Spot
	require.NoError(t, asJSON(map[string]any{
		"a": map[string]any{"settings": map[string]any{"calendar": map[string]any{"id": "x", "connection_id": family.ID}}},
		"b": map[string]any{"settings": map[string]any{"photos": map[string]any{"source": "immich", "album_ids": []uint{trips.ID}}}},
	}, &spots))
	hall := &model.Device{Name: "Hall", Source: model.SourceGallery}
	require.NoError(t, db.Create(hall).Error)
	_, err := SetScheduleBinding(db, hall.ID, "00000001", model.SourcePage, nil, "", nil, nil, nil, PageChoice{&page.ID, &spots})
	require.NoError(t, err)
	using := func(c model.Connection) []string {
		frames, err := FramesUsingConnection(db, c)
		require.NoError(t, err)
		return (&InUseError{Devices: frames}).DeviceNames()
	}
	assert.Equal(t, []string{"Hall"}, using(family))
	assert.Equal(t, []string{"Hall"}, using(home), "for its album")
	assert.Empty(t, using(work))
	assert.ErrorContains(t, refuseIfAlbumsUsed(db, []model.Album{trips}), "Hall")

	// Not for what is only remembered: a schedule on storage, another source
	config := db.Model(hall).Select("device_config")
	require.NoError(t, config.Updates(model.Device{DeviceConfig: `{"rotate_schedules":[{"id":"00000001","source":"storage"}]}`}).Error)
	assert.NoError(t, refuseIfAlbumsUsed(db, []model.Album{trips}))
	_, err = SetScheduleBinding(db, hall.ID, "00000001", model.SourcePage, nil, "", nil, nil, nil, PageChoice{&page.ID, &spots})
	require.NoError(t, err)
	require.NoError(t, config.Updates(model.Device{DeviceConfig: `{}`}).Error)
	assert.Equal(t, []string{"Hall"}, using(family))
	_, err = SetScheduleBinding(db, hall.ID, "00000001", model.SourceFractal, nil, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	assert.Empty(t, using(family))
	assert.NoError(t, refuseIfAlbumsUsed(db, []model.Album{trips}))
}

// What is deleted goes from what frames only remember, and a widget that is no
// longer on a page doesn't hold up anything.
func TestDeletedPhotosAreForgottenOnPages(t *testing.T) {
	db := setupGoogleDB(t)
	home := model.Connection{Source: model.SourceImmich, Name: "Home"}
	work := model.Connection{Source: model.SourceImmich, Name: "Work"}
	require.NoError(t, db.Create(&home).Error)
	require.NoError(t, db.Create(&work).Error)
	albums := []model.Album{
		{Source: model.SourceImmich, ExternalID: "a", ConnectionID: &home.ID},
		{Source: model.SourceImmich, ExternalID: "b", ConnectionID: &home.ID},
		{Source: model.SourceImmich, ExternalID: "c", ConnectionID: &work.ID},
	}
	require.NoError(t, db.Create(&albums).Error)
	page := namedPage(t, db, widget.LayoutDashboard, photoItem("cards", nil), photoItem("cards", nil))
	photos := func(connection any, ids ...uint) model.Spot {
		return model.Spot{Settings: map[string]any{"photos": map[string]any{"source": "immich", "connection_id": connection, "album_ids": ids}}}
	}
	hall := &model.Device{Name: "Hall"}
	require.NoError(t, db.Create(hall).Error)
	set := func(source string, spots map[string]model.Spot) {
		_, err := SetDevicePage(db, hall.ID, source, PageChoice{&page.ID, &spots})
		require.NoError(t, err)
	}
	albumsOf := func(spot string) any {
		setups, err := PageSetupsFor(db, []uint{hall.ID})
		require.NoError(t, err)
		picked, _ := setups[hall.ID][0].Spots[spot].Settings["photos"].(map[string]any)
		return picked["album_ids"]
	}
	set(model.SourcePage, map[string]model.Spot{
		"a": photos(home.ID, albums[0].ID, albums[1].ID, albums[2].ID), "b": photos(nil, albums[2].ID),
	})
	require.NoError(t, db.First(hall, hall.ID).Error)
	assert.Equal(t, model.SourcePage, hall.Source, "with the page, which can't be deleted from now on")
	assert.Equal(t, []any{float64(albums[0].ID), float64(albums[1].ID)}, albumsOf("a"), "without another account's")
	users, err := FramesUsingConnection(db, work)
	require.NoError(t, err)
	assert.Len(t, users, 1)

	// Off the page, but still in the setup
	_, err = SavePage(db, page.ID, page.Name, page.Layout, "", nil, page.Items[:1])
	require.NoError(t, err)
	users, err = FramesUsingConnection(db, work)
	require.NoError(t, err)
	assert.Empty(t, users)

	// Or another widget is in its place
	users, err = FramesUsingConnection(db, home)
	require.NoError(t, err)
	assert.Len(t, users, 1)
	other, err := SavePage(db, page.ID, page.Name, page.Layout, "", nil, []model.PageItem{{ID: "a", Zone: "cards", Widget: widget.Date}})
	require.NoError(t, err)
	assert.NotEqual(t, "a", other.Items[0].ID, "what frames have there isn't for it")
	users, err = FramesUsingConnection(db, home)
	require.NoError(t, err)
	assert.Empty(t, users)

	require.NoError(t, forgetOnPages(db, nil, []uint{albums[0].ID}))
	assert.Equal(t, []any{float64(albums[1].ID)}, albumsOf("a"))
	assert.Equal(t, []any{float64(albums[2].ID)}, albumsOf("b"))
	require.NoError(t, forgetOnPages(db, &home.ID, []uint{albums[1].ID}))
	assert.Nil(t, albumsOf("a"))
	require.NoError(t, forgetOnPages(db, nil, []uint{albums[2].ID}))
	assert.Nil(t, albumsOf("b"), "to be chosen again, not all photos")
}

// pagePhotos is a painter with a gallery of photos of width × height, each in
// its own gray.
func pagePhotos(t *testing.T, sizes ...[2]int) (*PagePainter, *gorm.DB, []uint) {
	t.Helper()
	db := setupGoogleDB(t)
	require.NoError(t, db.AutoMigrate(&model.DeviceHistory{}))
	dir := t.TempDir()
	var ids []uint
	for i, size := range sizes {
		img := image.NewGray(image.Rect(0, 0, size[0], size[1]))
		for p := range img.Pix {
			img.Pix[p] = uint8(40 * (i + 1))
		}
		path := filepath.Join(dir, fmt.Sprintf("%d.png", i))
		f, err := os.Create(path)
		require.NoError(t, err)
		require.NoError(t, png.Encode(f, img))
		require.NoError(t, f.Close())
		orientation := "landscape"
		if size[1] > size[0] {
			orientation = "portrait"
		}
		row := model.Image{Source: model.SourceGallery, FilePath: path, Orientation: orientation}
		require.NoError(t, db.Create(&row).Error)
		ids = append(ids, row.ID)
	}
	sources := imagesource.NewRegistry()
	sources.Register(NewGallerySource(db, dir))
	painter := widget.NewPainter()
	t.Cleanup(painter.Close)
	p := NewPagePainter(painter, weather.NewClient(), nil, nil)
	p.UsePhotos(db, sources)
	return p, db, ids
}

// whole is a page as a frame has it.
func whole(t *testing.T, db *gorm.DB, layout string, items ...model.PageItem) *model.Page {
	t.Helper()
	page, err := CheckedPage(db, layout, "", nil, items)
	require.NoError(t, err)
	page.ID = 7
	return page
}

func shownOnce(t *testing.T, p *PagePainter, page *model.Page, frame model.Device) []uint {
	t.Helper()
	var last model.DeviceHistory
	p.db.Order("id desc").Limit(1).Find(&last)
	painted, err := p.PaintPage(context.Background(), page, frame, PagePicture{Width: 800, Height: 480})
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 800, 480), painted.Image.Bounds())
	painted.Record()
	var ids []uint
	require.NoError(t, p.db.Model(&model.DeviceHistory{}).Where("id > ?", last.ID).Order("id").Pluck("image_id", &ids).Error)
	return ids
}

func TestPaintPageWithPhotos(t *testing.T) {
	p, db, ids := pagePhotos(t, [2]int{80, 60}, [2]int{80, 60}, [2]int{80, 60}, [2]int{80, 60})
	frame := model.Device{Name: "Hall"}
	require.NoError(t, db.Create(&frame).Error)
	photos := map[string]any{"source": "gallery"}
	page := whole(t, db, widget.LayoutDashboard, photoItem("cards", photos), photoItem("cards", photos))

	// Two at a time, none twice until all were there
	first, second := shownOnce(t, p, page, frame), shownOnce(t, p, page, frame)
	assert.ElementsMatch(t, ids, append(first, second...))

	// In date order it goes on where it was, apart from the frame's own photos
	page = whole(t, db, widget.LayoutPanel, photoItem("photo", map[string]any{"source": "gallery", "rotation_order": "oldest_first"}))
	assert.Equal(t, ids[:1], shownOnce(t, p, page, frame))
	require.NoError(t, RecordServed(db, frame.ID, "", ids[3:]))
	assert.Equal(t, ids[1:2], shownOnce(t, p, page, frame))
}

// Two photos of the same albums are two, in every order, as long as there are
// two.
func TestPhotosOfAPageDiffer(t *testing.T) {
	for _, order := range []string{model.RotationOldestFirst, model.RotationRandom} {
		p, db, ids := pagePhotos(t, [2]int{80, 60}, [2]int{80, 60}, [2]int{80, 60})
		frame := model.Device{Name: "Hall"}
		require.NoError(t, db.Create(&frame).Error)
		photos := map[string]any{"source": "gallery", "rotation_order": order}
		page := whole(t, db, widget.LayoutDashboard, photoItem("cards", photos), photoItem("cards", photos))
		for turn := range 6 {
			both := shownOnce(t, p, page, frame)
			require.Len(t, both, 2)
			assert.NotEqual(t, both[0], both[1], "%s, turn %d", order, turn)
			if order == model.RotationOldestFirst {
				assert.Equal(t, []uint{ids[turn*2%3], ids[(turn*2+1)%3]}, both, "turn %d", turn)
			}
		}
		// As in a preview, which has no frame
		for range 5 {
			item, err := rotation{order: order, shown: ids[:2]}.next(func(q PickQuery) (model.Image, error) {
				return pickDBPhoto(db, "gallery", nil, order, q)
			}, []string{""}, nil, nil, false)
			require.NoError(t, err)
			assert.Equal(t, ids[2], item.ID, order)
		}
		preview, err := p.PreviewPage(context.Background(), WidgetPage(page), PagePicture{Width: 800, Height: 480}, true)
		require.NoError(t, err)
		previewed := map[uint]bool{}
		for _, one := range p.previewPhotos.kept {
			previewed[one.got.ImageIDs[0]] = true
		}
		assert.Len(t, previewed, 2, order)
		assert.NotEmpty(t, preview.JPEG)

		// One that lies the other way is better than the same again
		require.NoError(t, db.Model(&model.Image{}).Where("id = ?", ids[1]).Update("orientation", "portrait").Error)
		require.NoError(t, db.Where("id = ?", ids[2]).Delete(&model.Image{}).Error)
		assert.ElementsMatch(t, ids[:2], shownOnce(t, p, page, frame), order)
		require.NoError(t, db.Where("id <> ?", ids[0]).Delete(&model.Image{}).Error)
		assert.Equal(t, []uint{ids[0], ids[0]}, shownOnce(t, p, page, frame), order)
	}
}

// How far a frame got with the photos on a page is forgotten with the choice
// of them.
func TestRoundsGoWithTheirPhotos(t *testing.T) {
	db := setupGoogleDB(t)
	page := namedPage(t, db, widget.LayoutPanel, photoItem("photo", nil))
	frame := model.Device{Name: "Hall"}
	require.NoError(t, db.Create(&frame).Error)
	choose := func(schedule, source string) string {
		spots := map[string]model.Spot{"a": {Settings: map[string]any{"photos": map[string]any{"source": source}}}}
		if schedule == "" {
			_, err := SetDevicePage(db, frame.ID, model.SourcePage, PageChoice{&page.ID, &spots})
			require.NoError(t, err)
		} else {
			_, err := SetScheduleBinding(db, frame.ID, schedule, model.SourcePage, nil, "", nil, nil, nil, PageChoice{&page.ID, &spots})
			require.NoError(t, err)
		}
		choice := PhotoChoice{Source: source}
		require.NoError(t, choice.check(db))
		round := choice.round(page.ID)
		db.Create(&model.DeviceRoundImage{DeviceID: frame.ID, ScheduleID: round, ImageID: 1})
		return round
	}
	rounds := func() (names []string) {
		db.Model(&model.DeviceRoundImage{}).Order("schedule_id").Pluck("schedule_id", &names)
		return names
	}
	gallery := choose("", "gallery")
	immich := choose("00000001", "immich")
	assert.ElementsMatch(t, []string{gallery, immich}, rounds())
	pexels := choose("", "pexels")
	assert.ElementsMatch(t, []string{pexels, immich}, rounds())
	require.NoError(t, db.Where("1 = 1").Delete(&model.DeviceScheduleBinding{}).Error)
	require.NoError(t, db.Model(&frame).Update("source", model.SourceGallery).Error)
	require.NoError(t, DeletePage(db, page.ID))
	assert.Empty(t, rounds())
}

// Without a photo a page is drawn all the same, unless it lies on it.
func TestPaintPageWithoutPhotos(t *testing.T) {
	p, db, _ := pagePhotos(t)
	card := whole(t, db, widget.LayoutDashboard, photoItem("cards", map[string]any{"source": "gallery"}))
	assert.Empty(t, shownOnce(t, p, card, model.Device{ID: 1}))
	panel := whole(t, db, widget.LayoutPanel, photoItem("photo", map[string]any{"source": "gallery"}))
	_, err := p.PaintPage(context.Background(), panel, model.Device{ID: 1}, PagePicture{Width: 800, Height: 480})
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestPhotosFitTheirSpace(t *testing.T) {
	p, db, ids := pagePhotos(t, [2]int{60, 80}, [2]int{80, 60})
	// The tall one beside two others
	tall, wide := photoItem("cards", map[string]any{"source": "gallery"}), photoItem("cards", map[string]any{"source": "gallery"})
	tall.Size = widget.CardTall
	date := model.PageItem{Zone: "cards", Widget: widget.Date}
	page := whole(t, db, widget.LayoutDashboard, tall, wide, date)
	for range 3 {
		require.NoError(t, db.Where("1 = 1").Delete(&model.DeviceRoundImage{}).Error)
		require.NoError(t, db.Where("1 = 1").Delete(&model.DeviceHistory{}).Error)
		assert.Equal(t, ids, shownOnce(t, p, page, model.Device{ID: 1}))
	}
}

// Two photos together fill the space of one, whatever the page is made of.
func TestCollageOnAPage(t *testing.T) {
	ctx, panel := context.Background(), PagePicture{Width: 800, Height: 480}
	// The photos shown, and whether the two places differ
	show := func(p *PagePainter, page *model.Page, a, b image.Point) (int, bool) {
		painted, err := p.PaintPage(ctx, page, model.Device{ID: 1}, panel)
		require.NoError(t, err)
		painted.Record()
		var ids int64
		require.NoError(t, p.db.Model(&model.DeviceHistory{}).Count(&ids).Error)
		require.NoError(t, p.db.Where("1 = 1").Delete(&model.DeviceHistory{}).Error)
		require.NoError(t, p.db.Where("1 = 1").Delete(&model.DeviceRoundImage{}).Error)
		gray := func(at image.Point) int {
			r, _, _, _ := painted.Image.At(at.X, at.Y).RGBA()
			return int(r >> 8)
		}
		return int(ids), max(gray(a), gray(b))-min(gray(a), gray(b)) > 20
	}
	gallery := func(collage bool) map[string]any { return map[string]any{"source": "gallery", "collage": collage} }

	upright, db, _ := pagePhotos(t, [2]int{60, 80}, [2]int{60, 80})
	left, right := image.Pt(200, 240), image.Pt(600, 240)
	for _, layout := range []struct{ name, zone string }{{widget.LayoutDashboard, "cards"}, {widget.LayoutOverlay, "photo"}} {
		for _, collage := range []bool{true, false} {
			count, differ := show(upright, whole(t, db, layout.name, photoItem(layout.zone, gallery(collage))), left, right)
			assert.Equal(t, collage, differ, "%s %v", layout.name, collage)
			assert.Equal(t, map[bool]int{true: 2, false: 1}[collage], count, "%s %v", layout.name, collage)
		}
	}

	// In HTML the space is as it turns out: a tall one on a wide frame
	lying, db, _ := pagePhotos(t, [2]int{80, 60}, [2]int{80, 60})
	in := func(width int) *model.Page {
		page, err := CheckedPage(db, widget.LayoutHTML, fmt.Sprintf(
			`<widget type="core/photo" id="photo" style="display: block; width: %dpx; height: 480px"></widget>`, width), nil, nil)
		require.NoError(t, err)
		page.ID = 7
		page.Items[0].Settings = map[string]any{"photos": gallery(true)}
		return page
	}
	top, bottom := image.Pt(100, 120), image.Pt(100, 360)
	count, differ := show(lying, in(240), top, bottom)
	assert.True(t, differ)
	assert.Equal(t, 2, count)
	// One fills a square better
	count, _ = show(lying, in(480), top, bottom)
	assert.Equal(t, 1, count)

	// The preview has two as well, and turning it off and on shows no photo again
	shot, err := lying.PreviewPage(ctx, WidgetPage(in(240)), panel, true)
	require.NoError(t, err)
	img, err := jpeg.Decode(bytes.NewReader(shot.JPEG))
	require.NoError(t, err)
	assert.NotEqual(t, img.At(top.X, top.Y), img.At(bottom.X, bottom.Y))
	assert.Equal(t, PhotoChoice{Source: "gallery"}.round(7), PhotoChoice{Source: "gallery", Collage: true}.round(7))
}

// A preview takes real photos, always the same, and counts none as shown.
func TestPreviewPhotos(t *testing.T) {
	p, db, _ := pagePhotos(t, [2]int{80, 60}, [2]int{80, 60}, [2]int{80, 60})
	preview := func(choice map[string]any) string {
		page, err := CheckedPage(db, widget.LayoutPanel, "", nil, []model.PageItem{photoItem("photo", choice)})
		require.NoError(t, err)
		got, err := p.PreviewPage(context.Background(), WidgetPage(page), PagePicture{Width: 800, Height: 480}, true)
		require.NoError(t, err)
		assert.Len(t, got.Boxes, 1)
		return string(got.JPEG)
	}
	first := preview(map[string]any{"source": "gallery"})
	for range 4 {
		assert.Equal(t, first, preview(map[string]any{"source": "gallery"}))
	}
	var shown int64
	db.Model(&model.DeviceHistory{}).Count(&shown)
	assert.Zero(t, shown)
	example := preview(map[string]any{})
	assert.NotEqual(t, first, example)
	assert.Equal(t, example, preview(map[string]any{"source": "ai_generation", "ai_provider": "openai", "ai_prompt": "a cat"}), "nothing is made for it")
}

// Each photo on a card has its own date, in the time it was taken at where no
// time zone is known.
func TestPhotosKeepTheirDates(t *testing.T) {
	p, db, ids := pagePhotos(t, [2]int{80, 60})
	at := time.Date(2019, 7, 4, 23, 30, 0, 0, time.FixedZone("", 8*3600))
	require.NoError(t, db.Model(&model.Image{}).Where("id = ?", ids[0]).Update("photo_taken_at", at).Error)
	page := WidgetPage(whole(t, db, widget.LayoutDashboard, photoItem("cards", map[string]any{"source": "gallery"}), photoItem("cards", map[string]any{})))
	pic := PagePicture{Width: 800, Height: 480}
	_, err := p.previewPhotosOf(context.Background(), &page, &pic)
	require.NoError(t, err)
	items := p.scene(context.Background(), page, pic).Items
	require.NotNil(t, items[0].Taken)
	assert.Equal(t, "2019-07-04 23:30", items[0].Taken.UTC().Format("2006-01-02 15:04"))
	assert.True(t, items[0].TakenLocal)
	require.NotNil(t, items[1].Taken, "an example has one too, to see what it looks like")
	assert.Less(t, time.Since(*items[1].Taken), 2*366*24*time.Hour)
}

// What a frame still has to choose is an example, not an empty place.
// The one to be sent is in its place, and nothing else is asked for it.
func TestPreviewWithAChosenPhoto(t *testing.T) {
	p, db, ids := pagePhotos(t, [2]int{80, 60})
	page, err := CheckedPage(db, widget.LayoutDashboard, "", nil, []model.PageItem{
		{ID: "a", Zone: "cards", Widget: widget.Photo}, {ID: "b", Zone: "cards", Widget: widget.Photo},
	})
	require.NoError(t, err)
	red := image.NewRGBA(image.Rect(0, 0, 200, 200))
	draw.Draw(red, red.Rect, image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	loads := 0
	isRed := func(item int, x int) bool {
		got, err := p.PreviewPage(context.Background(), WidgetPage(page), PagePicture{
			Width: 800, Height: 480, Item: page.Items[item].ID,
			Chosen: &ChosenPhoto{Key: fmt.Sprint(ids[0]), Load: func() (image.Image, PhotoTaken, error) {
				loads++
				return red, PhotoTaken{}, nil
			}},
		}, false)
		require.NoError(t, err)
		img, err := jpeg.Decode(bytes.NewReader(got.JPEG))
		require.NoError(t, err)
		r, g, _, _ := img.At(x*img.Bounds().Dx()/800, img.Bounds().Dy()/2).RGBA()
		return r > 0xc000 && g < 0x6000
	}
	assert.True(t, isRed(0, 200))
	assert.False(t, isRed(0, 600))
	assert.True(t, isRed(1, 600), "another place is another preview")
	assert.False(t, isRed(1, 200))
	assert.Equal(t, 1, loads)

	_, err = p.PreviewPage(context.Background(), WidgetPage(page), PagePicture{
		Width: 800, Height: 480, Item: page.Items[0].ID,
		Chosen: &ChosenPhoto{Key: "99", Load: func() (image.Image, PhotoTaken, error) { return nil, PhotoTaken{}, ErrPhotoMissing }},
	}, false)
	assert.ErrorIs(t, err, ErrPhotoMissing, "not an example in its place")
}

func TestPhotoFile(t *testing.T) {
	db := setupGoogleDB(t)
	m := NewConnectionManager(db, nil, nil, nil)
	_, _, err := m.PhotoFile(model.Image{Source: model.SourceGallery, FilePath: filepath.Join(t.TempDir(), "gone.jpg")})
	assert.ErrorIs(t, err, ErrPhotoMissing)

	own := filepath.Join(t.TempDir(), "own.jpg")
	require.NoError(t, os.WriteFile(own, []byte("x"), 0o600))
	file, done, err := m.PhotoFile(model.Image{Source: model.SourceGallery, FilePath: own})
	require.NoError(t, err)
	done()
	assert.Equal(t, own, file)
	assert.FileExists(t, own, "only a download goes")

	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/a.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("photo"))
	}))
	defer web.Close()
	file, done, err = m.PhotoFile(model.Image{Source: model.SourcePexels, FilePath: web.URL + "/a.jpg"})
	require.NoError(t, err)
	got, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, "photo", string(got))
	done()
	assert.NoFileExists(t, file)
	_, _, err = m.PhotoFile(model.Image{Source: model.SourcePexels, FilePath: web.URL + "/b.jpg"})
	assert.ErrorContains(t, err, "failed to download pexels photo: status 404")
	_, _, err = m.PhotoFile(model.Image{Source: model.SourceSynologyPhotos, ExternalID: "x"})
	assert.ErrorContains(t, err, "invalid synology photo id")
}

// A look at a photo takes the smaller copy that Immich or Nextcloud has, and a
// frame gets the original.
func TestPreviewsTakeTheSmallerCopy(t *testing.T) {
	var original atomic.Int32
	var broken atomic.Bool
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/original"):
			original.Add(1)
			w.Write(ncJPEG(t, 800, 600))
		case strings.HasSuffix(r.URL.Path, "/thumbnail") && r.URL.Query().Get("size") == "preview":
			if broken.Load() {
				w.Write([]byte("not a picture"))
				return
			}
			w.Write(ncJPEG(t, 80, 60))
		default:
			http.NotFound(w, r)
		}
	}))
	defer web.Close()
	_, db, conn, conns := immichService(t, model.ImmichConfig{URL: web.URL, APIKey: "key"})
	img := model.Image{Source: model.SourceImmich, ExternalID: "a", ConnectionID: &conn.ID, Orientation: "landscape"}
	require.NoError(t, db.Create(&img).Error)

	photo, err := conns.PreviewPhoto(img)
	require.NoError(t, err)
	assert.Equal(t, 80, photo.Bounds().Dx())
	source := NewImmichSource(db, conns)
	got, err := source.Fetch(&imagesource.Request{Device: &model.Device{}, Width: 800, Height: 480, Preview: true})
	require.NoError(t, err)
	assert.Equal(t, 80, got.Image.Bounds().Dx())
	assert.Zero(t, original.Load())
	_, err = source.Fetch(&imagesource.Request{Device: &model.Device{}, Width: 800, Height: 480})
	require.NoError(t, err)
	assert.EqualValues(t, 1, original.Load(), "for a frame")

	// Without one that can be read, the original. Without ImageMagick here that
	// can't be read either.
	broken.Store(true)
	_, _ = conns.PreviewPhoto(img)
	_, _ = source.Fetch(&imagesource.Request{Device: &model.Device{}, Width: 800, Height: 480, Preview: true})
	assert.EqualValues(t, 3, original.Load())
}

func TestPreviewsOfNextcloudTakeTheSmallerCopy(t *testing.T) {
	stubConverter(t, false)
	f := newFakeNextcloud(t)
	_, db, conn, conns := nextcloudManaged(t, f.srv.URL)
	f.preview.Store(ncJPEG(t, 80, 60))
	img := model.Image{Source: model.SourceNextcloudMemories, ExternalID: "11", ConnectionID: &conn.ID, Orientation: "landscape"}
	require.NoError(t, db.Create(&img).Error)
	photo, err := conns.PreviewPhoto(img)
	require.NoError(t, err)
	assert.Equal(t, 80, photo.Bounds().Dx())
	got, err := NewNextcloudSource(db, conns).Fetch(&imagesource.Request{Device: &model.Device{}, Width: 800, Height: 480, Preview: true})
	require.NoError(t, err)
	assert.Equal(t, 80, got.Image.Bounds().Dx())
}

// Another color has nothing read again: not the photo, its faces, nor what
// Home Assistant says.
func TestPreviewsReadOnce(t *testing.T) {
	p, db, _ := pagePhotos(t, [2]int{80, 60})
	home := hatest.New(t, map[string]string{
		"/api/states/sensor.kitchen": `{"entity_id":"sensor.kitchen","state":"21.4","attributes":{"friendly_name":"Kitchen"}}`,
	})
	p.home.client = home.Client
	page := whole(t, db, widget.LayoutDashboard, photoItem("cards", map[string]any{"source": "gallery"}),
		model.PageItem{Zone: "cards", Widget: widget.HAValue, Settings: map[string]any{"entity": "sensor.kitchen"}})
	pic := PagePicture{Width: 800, Height: 480}
	for _, color := range []string{"", "blue", "red"} {
		page.Items[1].Color = color
		got, err := p.PreviewPage(context.Background(), WidgetPage(page), pic, false)
		require.NoError(t, err)
		assert.Contains(t, got.Boxes[1].Text, "21.4")
	}
	asked := func(h *hatest.Home) int {
		return len(slices.DeleteFunc(h.Asked(), func(one string) bool { return one != "GET /api/states/sensor.kitchen" }))
	}
	assert.Equal(t, 1, asked(home))
	_, err := p.PreviewPage(context.Background(), WidgetPage(page), pic, true)
	require.NoError(t, err)
	assert.Equal(t, 2, asked(home), "as it is now, when that is asked for")
	other := hatest.New(t, map[string]string{
		"/api/states/sensor.kitchen": `{"entity_id":"sensor.kitchen","state":"9.5","attributes":{"friendly_name":"Kitchen"}}`,
	})
	p.home.client = other.Client
	page.Items[1].Color = "green"
	got, err := p.PreviewPage(context.Background(), WidgetPage(page), pic, false)
	require.NoError(t, err)
	assert.Contains(t, got.Boxes[1].Text, "9.5", "of the one connected now")
	require.Len(t, p.previewPhotos.kept, 1)
	for _, one := range p.previewPhotos.kept {
		assert.IsType(t, &widget.Prepared{}, one.got.Image)
		assert.Same(t, one.got.Image, covering(one.got.Image, 40, 30), "as it was prepared")
	}
}

func TestPreviewOfAPageNotSetUp(t *testing.T) {
	p, db, _ := pagePhotos(t)
	preview := func(item model.PageItem) string {
		page, err := CheckedPage(db, widget.LayoutDashboard, "", nil, []model.PageItem{item})
		require.NoError(t, err)
		got, err := p.PreviewPage(context.Background(), WidgetPage(page), PagePicture{Width: 800, Height: 480}, false)
		require.NoError(t, err)
		require.Len(t, got.Boxes, 1)
		return got.Boxes[0].Text
	}
	for _, id := range []string{widget.Calendar, widget.Weather, widget.HAValue} {
		sample := widget.Find(id).Sample
		require.NotEmpty(t, sample.Data, id)
		assert.NotContains(t, preview(model.PageItem{Zone: "cards", Widget: id}), "Nothing planned", id)
	}
	assert.Contains(t, preview(model.PageItem{Zone: "cards", Widget: widget.Calendar}), "Today")
}

func TestPreviewsAreKept(t *testing.T) {
	p, db, _ := pagePhotos(t)
	page, err := CheckedPage(db, widget.LayoutDashboard, "", nil, []model.PageItem{{Zone: "cards", Widget: widget.Calendar}})
	require.NoError(t, err)
	pic := PagePicture{Width: 800, Height: 480}
	preview := func(pic PagePicture, fresh bool) PagePreview {
		got, err := p.PreviewPage(context.Background(), WidgetPage(page), pic, fresh)
		require.NoError(t, err)
		return got
	}
	mark := func(age time.Duration) {
		for key, one := range p.drawn.kept {
			one.JPEG, one.at = []byte("kept"), time.Now().Add(-age)
			p.drawn.kept[key] = one
		}
	}
	first := preview(pic, false)
	assert.False(t, first.Old)
	mark(0)
	got := preview(pic, false)
	assert.Equal(t, "kept", string(got.JPEG))
	assert.Equal(t, first.Boxes, got.Boxes)
	assert.False(t, got.Old)
	mark(time.Hour)
	assert.True(t, preview(pic, false).Old, "shown at once, but to be asked for again")
	assert.NotEqual(t, "kept", string(preview(pic, true).JPEG))
	assert.False(t, preview(pic, false).Old)

	mark(0)
	assert.NotEqual(t, "kept", string(preview(PagePicture{Width: 480, Height: 800}, false).JPEG), "another frame")
	mark(0)
	page.Items[0].Color = "blue"
	assert.NotEqual(t, "kept", string(preview(pic, false).JPEG), "another color")
	for _, color := range []*string{&page.Items[0].Text, &page.Items[0].Accent} {
		mark(0)
		*color = "green"
		assert.NotEqual(t, "kept", string(preview(pic, false).JPEG), "another color on it")
	}
}

// Without its photo or data a preview is shown, and asked for again next time.
func TestPreviewsWithSomethingMissingAreOld(t *testing.T) {
	p, db, _ := pagePhotos(t)
	preview := func(item model.PageItem, fresh bool) PagePreview {
		page, err := CheckedPage(db, widget.LayoutDashboard, "", nil, []model.PageItem{item})
		require.NoError(t, err)
		got, err := p.PreviewPage(context.Background(), WidgetPage(page), PagePicture{Width: 800, Height: 480}, fresh)
		require.NoError(t, err)
		return got
	}
	item := photoItem("cards", map[string]any{"source": "gallery"}) // Which has none
	assert.False(t, preview(item, false).Old, "nothing newer there is")
	assert.True(t, preview(item, false).Old)
	assert.False(t, preview(item, true).Old, "or it would be asked for forever")
}

func TestPreviewsKeptHaveALimit(t *testing.T) {
	var c pagePreviews
	for i := range 5 {
		c.add([32]byte{byte(i)}, PagePreview{JPEG: make([]byte, previewRoom/3), missing: i%2 == 0})
	}
	assert.Len(t, c.kept, 3)
	_, ok := c.find([32]byte{4})
	assert.True(t, ok)
	_, ok = c.find([32]byte{0})
	assert.False(t, ok)
	c.add([32]byte{9}, PagePreview{JPEG: make([]byte, previewRoom+1)})
	assert.Len(t, c.kept, 1, "one always")
}

// What a preview fetched is there for the next letter typed.
func TestRecent(t *testing.T) {
	asked := 0
	r := recent[int]{keep: time.Minute, most: 3}
	fetch := func() (int, error) { asked++; return asked, nil }
	for i := range 5 {
		_, _ = r.get(fmt.Sprint(i), fetch)
		got, err := r.get(fmt.Sprint(i), fetch)
		require.NoError(t, err)
		assert.Equal(t, i+1, got)
	}
	assert.Len(t, r.kept, 3)
	r.kept["4"].at = time.Now().Add(-2 * time.Minute)
	got, _ := r.get("4", fetch)
	assert.Equal(t, 6, got, "it was too old")
	for range 2 {
		_, err := r.get("broken", func() (int, error) { asked++; return 0, errors.New("gone") })
		assert.Error(t, err)
	}
	assert.Equal(t, 8, asked, "a failure isn't kept")
}

// countOf is how many pixels have about that color.
func countOf(img image.Image, want color.RGBA) int {
	near := func(a uint32, b uint8) bool { return max(int(a>>8), int(b))-min(int(a>>8), int(b)) < 6 }
	count := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			if r, g, b, _ := img.At(x, y).RGBA(); near(r, want.R) && near(g, want.G) && near(b, want.B) {
				count++
			}
		}
	}
	return count
}

// The converter makes white, black and the color of an ink without stray dots.
func TestPageColorsAreCleanOnAPanel(t *testing.T) {
	requireCLI(t)
	processor := NewProcessorService()
	settings := &photoframe.ProcessingSettings{
		Exposure: 1, Saturation: 1, Contrast: 1, ToneMode: "contrast",
		ColorMethod: "rgb", DitherAlgorithm: "floyd-steinberg", CompressDynamicRange: true,
	}
	inks := []struct{ drawn, ink color.RGBA }{
		{color.RGBA{255, 255, 255, 255}, color.RGBA{255, 255, 255, 255}},
		{color.RGBA{0, 0, 0, 255}, color.RGBA{0, 0, 0, 255}},
		{color.RGBA{0xb3, 0x26, 0x0e, 255}, color.RGBA{255, 0, 0, 255}},
		{color.RGBA{0xff, 0xec, 0x30, 255}, color.RGBA{255, 255, 0, 255}},
		{color.RGBA{0x2a, 0x4d, 0xb0, 255}, color.RGBA{0, 0, 255, 255}},
		{color.RGBA{0x3d, 0x8a, 0x4a, 255}, color.RGBA{0, 255, 0, 255}},
	}
	page := image.NewRGBA(image.Rect(0, 0, 100*len(inks), 100))
	for i, one := range inks {
		draw.Draw(page, image.Rect(100*i, 0, 100*i+100, 100), image.NewUniform(one.drawn), image.Point{}, draw.Src)
	}
	opts := processor.MapPageSettings(settings, nil, ColorPalette)
	opts["dimension"], opts["format"] = "600x100", "png"
	out, _, err := processor.ProcessImage(page, opts)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	for i, one := range inks {
		solid := 0
		for y := 10; y < 90; y++ {
			for x := 100*i + 10; x < 100*i+90; x++ {
				if r, g, b, _ := img.At(x, y).RGBA(); uint8(r>>8) == one.ink.R && uint8(g>>8) == one.ink.G && uint8(b>>8) == one.ink.B {
					solid++
				}
			}
		}
		least := 6300 // Of 6400
		if one.ink == (color.RGBA{255, 255, 0, 255}) {
			least = 5500 // No yellow is closer
		}
		assert.Greater(t, solid, least, "%v", one.ink)
	}
}

// The grays the page editors offer for a panel (colorsFor in both) are each of
// one shade there.
func TestGraysOfThePageEditorsAreClean(t *testing.T) {
	requireCLI(t)
	processor := NewProcessorService()
	for levels, grays := range map[ColorModel][]uint8{
		16: {255, 219, 173, 134, 99, 56, 0},
		4:  {255, 134, 56, 0},
		2:  {255, 0},
	} {
		page := image.NewRGBA(image.Rect(0, 0, 800, 100))
		for i, gray := range grays {
			draw.Draw(page, image.Rect(100*i, 0, 800, 100), image.NewUniform(color.Gray{Y: gray}), image.Point{}, draw.Src)
		}
		opts := processor.MapPageSettings(nil, nil, levels)
		opts["dimension"], opts["format"] = "800x100", "png"
		out, _, err := processor.ProcessImage(page, opts)
		require.NoError(t, err)
		img, err := png.Decode(bytes.NewReader(out))
		require.NoError(t, err)
		last := 256
		for i, gray := range grays {
			shades := map[int]int{}
			for y := 10; y < 90; y++ {
				for x := 100*i + 10; x < 100*i+90; x++ {
					r, _, _, _ := img.At(x, y).RGBA()
					shades[int(r>>8)]++
				}
			}
			most := 0
			for shade, count := range shades {
				if count > shades[most] {
					most = shade
				}
			}
			assert.Greater(t, shades[most], 6300, "%d of %d levels: %v", gray, levels, shades)
			assert.Less(t, most, last, "each another")
			last = most
		}
	}
}

// A panel without colors shows a card's as the converter makes it of any photo's:
// a shade, or dots.
func TestPageIsConvertedLikeAPhoto(t *testing.T) {
	requireCLI(t)
	painter := widget.NewPainter()
	defer painter.Close()
	processor := NewProcessorService()
	drawn, err := painter.Paint(context.Background(), widget.Scene{
		Page:  widget.Page{Layout: widget.LayoutDashboard, Items: []widget.Item{{Zone: widget.ZoneCards, Widget: widget.Find(widget.Date)}}},
		Width: 400, Height: 300, Now: time.Now(),
	})
	require.NoError(t, err)
	for _, levels := range []ColorModel{16, 4, 2} {
		opts := processor.MapPageSettings(nil, nil, levels)
		opts["dimension"], opts["format"] = "400x300", "png"
		out, _, err := processor.ProcessImage(drawn.Image, opts)
		require.NoError(t, err)
		img, err := png.Decode(bytes.NewReader(out))
		require.NoError(t, err)
		shades := map[uint32]int{}
		for y := range 300 {
			for x := range 400 {
				r, _, _, _ := img.At(x, y).RGBA()
				shades[r>>8]++
			}
		}
		assert.LessOrEqual(t, len(shades), int(levels))
		// The orange card is more than half of the page, its text is black
		assert.Less(t, shades[255], 90000, "%d levels: %v", levels, shades)
		assert.Greater(t, shades[0], 2000, "%d levels: %v", levels, shades)
		if levels > 2 {
			assert.Greater(t, 120000-shades[0]-shades[255], 50000, "%d levels: %v", levels, shades)
		}
	}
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
	photos, _, _ := pagePhotos(t, [2]int{80, 60})
	s.pages.UsePhotos(photos.db, photos.sources)
	day := namedPage(t, db, widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: widget.Date})
	panel := namedPage(t, db, widget.LayoutPanel, photoItem("photo", nil))

	require.NoError(t, s.PushPage(context.Background(), dev.ID, day.ID))
	assert.Len(t, frame.pushed(), 1)
	// The thumbnail has the colors of the preview
	kept, err := os.ReadFile(s.LargePicturePath(dev.ID))
	require.NoError(t, err)
	sent, err := jpeg.Decode(bytes.NewReader(kept))
	require.NoError(t, err)
	preview, err := s.pages.PreviewPage(context.Background(), WidgetPage(day), PagePicture{Width: 800, Height: 480}, true)
	require.NoError(t, err)
	previewed, err := jpeg.Decode(bytes.NewReader(preview.JPEG))
	require.NoError(t, err)
	assert.Greater(t, countOf(previewed, color.RGBA{0xe8, 0x95, 0x4a, 255}), 10000, "its orange card")
	assert.InDelta(t, countOf(previewed, color.RGBA{0xe8, 0x95, 0x4a, 255}), countOf(sent, color.RGBA{0xe8, 0x95, 0x4a, 255}), 3000)
	assert.ErrorIs(t, s.PushPage(context.Background(), dev.ID, panel.ID), ErrNoPhotoChosen)
	spots := map[string]model.Spot{"a": {Settings: map[string]any{"photos": map[string]any{"source": "gallery"}}}}
	_, err = SetScheduleBinding(db, dev.ID, "00000001", model.SourcePage, nil, "", nil, nil, nil, PageChoice{&panel.ID, &spots})
	require.NoError(t, err)
	require.NoError(t, s.PushPage(context.Background(), dev.ID, panel.ID), "as its schedule has it")
	var shown int64
	photos.db.Model(&model.DeviceHistory{}).Where("device_id = ?", dev.ID).Count(&shown)
	assert.EqualValues(t, 1, shown, "its photo is counted")
	assert.ErrorIs(t, s.PushPage(context.Background(), dev.ID, 99), ErrPageNotFound)
	assert.ErrorIs(t, s.PushPage(context.Background(), 99, day.ID), ErrDeviceNotFound)

	// A photo sent to the frame is on the page it shows its photos on
	send := func() []byte {
		require.NoError(t, s.PushToDevice(context.Background(), dev.ID, nil, writePNG(t, 80, 48), PhotoTaken{}))
		pushed := frame.pushed()
		return pushed[len(pushed)-1]
	}
	onPanel := send()
	_, err = SetScheduleBinding(db, dev.ID, "00000001", "", nil, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	alone := send()
	assert.NotEqual(t, onPanel, alone)
	require.NoError(t, db.Model(dev).Updates(map[string]any{"source": model.SourcePage, "page_id": day.ID}).Error)
	assert.Equal(t, alone, send(), "or by itself, if that has none to be around")
	photos.db.Model(&model.DeviceHistory{}).Where("device_id = ?", dev.ID).Count(&shown)
	assert.EqualValues(t, 1, shown)
}

// A photo can be sent to the place of one of those on a page: all else stays,
// and it isn't what the page is around.
func TestPushPhotoToItsPlace(t *testing.T) {
	requireCLI(t)
	painter := widget.NewPainter()
	defer painter.Close()
	s, db := pushService(t, painter)
	frame := newPushFrame(t, `{"width":800,"height":480,"display_type":"spectra6","version":"2.28.0","image_accept":"image/png"}`)
	dev := &model.Device{Name: "Hall", Host: strings.TrimPrefix(frame.srv.URL, "http://"), Width: 800, Height: 480}
	require.NoError(t, db.Create(dev).Error)
	page := namedPage(t, db, widget.LayoutDashboard,
		model.PageItem{Zone: "cards", Size: "large", Widget: widget.Photo}, model.PageItem{Zone: "cards", Size: "large", Widget: widget.Photo})
	off := map[string]model.Spot{page.Items[1].ID: {Widget: model.NoWidget}}
	_, err := SetScheduleBinding(db, dev.ID, "00000001", model.SourcePage, nil, "", nil, nil, nil, PageChoice{&page.ID, &off})
	require.ErrorIs(t, err, ErrInvalidPage, "the first still has no photos")
	off[page.Items[0].ID] = model.Spot{Settings: map[string]any{"photos": map[string]any{"source": "gallery"}}}
	_, err = SetScheduleBinding(db, dev.ID, "00000001", model.SourcePage, nil, "", nil, nil, nil, PageChoice{&page.ID, &off})
	require.NoError(t, err)
	gray, _, _ := pagePhotos(t, [2]int{80, 60})
	s.pages.UsePhotos(gray.db, gray.sources)
	both := map[string]model.Spot{page.Items[0].ID: off[page.Items[0].ID], page.Items[1].ID: off[page.Items[0].ID]}
	require.NoError(t, db.Create(&model.PageSetup{DeviceID: dev.ID, PageID: page.ID, Spots: both}).Error)

	red := image.NewRGBA(image.Rect(0, 0, 400, 400))
	draw.Draw(red, red.Bounds(), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	path := filepath.Join(t.TempDir(), "red.png")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, red))
	require.NoError(t, f.Close())
	isRed := func(x int) bool {
		pushed := frame.pushed()
		img, err := png.Decode(bytes.NewReader(pushed[len(pushed)-1]))
		require.NoError(t, err)
		red := 0 // Of an area: gray is made of dots of every color
		for i := range 400 {
			if r, g, _, _ := img.At(x+i%20, 240+i/20).RGBA(); r > 0x7000 && g < 0x6000 {
				red++
			}
		}
		return red > 300
	}
	send := func(schedule string, item int) error {
		at := PhotoPlace{PageID: page.ID, ScheduleID: schedule, Item: page.Items[item].ID}
		return s.PushPhotoTo(context.Background(), dev.ID, at, path, PhotoTaken{})
	}
	require.NoError(t, send("", 0))
	assert.True(t, isRed(200))
	assert.False(t, isRed(600))
	require.NoError(t, send("", 1))
	assert.False(t, isRed(200))
	assert.True(t, isRed(600))
	// The schedule doesn't have the second
	assert.NoError(t, send("00000001", 0))
	assert.ErrorIs(t, send("00000001", 1), ErrInvalidPage)
	at := PhotoPlace{PageID: 99, Item: "a"}
	assert.ErrorIs(t, s.PushPhotoTo(context.Background(), dev.ID, at, path, PhotoTaken{}), ErrPageNotFound)
	assert.ErrorIs(t, s.PushPhotoTo(context.Background(), 99, at, path, PhotoTaken{}), ErrDeviceNotFound)
	assert.Len(t, frame.pushed(), 3)
}

// A photo sent to a frame takes the place of the main photo of the page it
// shows, whatever that is made of, also one sent with Telegram.
func TestSentPhotoTakesTheMainPlace(t *testing.T) {
	requireCLI(t)
	painter := widget.NewPainter()
	defer painter.Close()
	s, db := pushService(t, painter)
	gray, _, _ := pagePhotos(t, [2]int{80, 60})
	s.pages.UsePhotos(gray.db, gray.sources)
	frame := newPushFrame(t, `{"width":800,"height":480,"display_type":"spectra6","version":"2.28.0","image_accept":"image/png"}`)
	host := strings.TrimPrefix(frame.srv.URL, "http://")
	red := image.NewRGBA(image.Rect(0, 0, 400, 400))
	draw.Draw(red, red.Bounds(), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	path := filepath.Join(t.TempDir(), "red.png")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, red))
	require.NoError(t, f.Close())
	// The share of the picture that is red, at the left and at the right
	reds := func(img image.Image) (left, right float64) {
		for x := 0; x < 800; x += 2 {
			for y := 0; y < 480; y += 2 {
				if r, g, _, _ := img.At(x, y).RGBA(); r > 0x7000 && g < 0x6000 {
					if x < 400 {
						left += 1.0 / (200 * 240)
					} else {
						right += 1.0 / (200 * 240)
					}
				}
			}
		}
		return left, right
	}
	last := func() image.Image {
		pushed := frame.pushed()
		img, err := png.Decode(bytes.NewReader(pushed[len(pushed)-1]))
		require.NoError(t, err)
		return img
	}
	small, large := photoItem("cards", nil), photoItem("cards", nil)
	large.Size = widget.CardLarge
	cards := namedPage(t, db, widget.LayoutDashboard, small, model.PageItem{Zone: "cards", Widget: widget.Date, Color: widget.White}, large)
	html, err := SavePage(db, 0, "Mine", widget.LayoutHTML, `<div style="display:flex;position:absolute;inset:0">
<widget id="one" type="core/photo" style="flex:1;height:100%"></widget>
<widget id="two" type="core/photo" style="flex:3;height:100%"></widget></div>`, nil, nil)
	require.NoError(t, err)
	none := namedPage(t, db, widget.LayoutDashboard, model.PageItem{Zone: "cards", Widget: widget.Date})
	filled := func(page *model.Page) map[string]model.Spot {
		spots := map[string]model.Spot{}
		for _, item := range page.Items {
			if item.Widget == widget.Photo {
				spots[item.ID] = model.Spot{Settings: map[string]any{"photos": map[string]any{"source": "gallery"}}}
			}
		}
		return spots
	}
	show := func(page *model.Page) *model.Device {
		spots := filled(page)
		dev := &model.Device{Name: "Hall", Host: host, Width: 800, Height: 480, Source: model.SourceGallery,
			DeviceConfig: `{"rotate_schedules":[{"id":"00000001","source":"url","url":"http://server/image/gallery","access_token":"x"}]}`}
		require.NoError(t, db.Create(dev).Error)
		_, err := SetScheduleBinding(db, dev.ID, "00000001", model.SourcePage, nil, "", nil, nil, nil, PageChoice{&page.ID, &spots})
		require.NoError(t, err)
		return dev
	}
	for name, dev := range map[string]*model.Device{"cards": show(cards), "html": show(html)} {
		for how, send := range map[string]func() error{
			"gallery":  func() error { return s.PushToDevice(context.Background(), dev.ID, nil, path, PhotoTaken{}) },
			"telegram": func() error { return s.PushToHost(context.Background(), dev, path, nil) },
		} {
			require.NoError(t, send())
			left, right := reds(last())
			assert.Greater(t, left+right, 0.6, "%s %s: in the larger", name, how)
			assert.Less(t, left+right, 1.7, "%s %s: with the rest of the page", name, how)
		}
		// As the preview has it
		photo := &ChosenPhoto{Key: "red", Load: func() (image.Image, PhotoTaken, error) { return red, PhotoTaken{}, nil }}
		page, drawn, err := s.PreviewPush(context.Background(), dev.ID, nil, photo, false)
		require.NoError(t, err)
		assert.NotEmpty(t, page)
		preview, err := jpeg.Decode(bytes.NewReader(drawn.JPEG))
		require.NoError(t, err)
		left, right := reds(last())
		previewLeft, previewRight := reds(preview)
		assert.InDelta(t, left, previewLeft, 0.1, name)
		assert.InDelta(t, right, previewRight, 0.1, name)
	}

	alone := func(dev *model.Device, schedule *string) {
		t.Helper()
		require.NoError(t, s.PushToDevice(context.Background(), dev.ID, schedule, path, PhotoTaken{}))
		left, right := reds(last())
		assert.Greater(t, left+right, 1.9)
		page, drawn, err := s.PreviewPush(context.Background(), dev.ID, schedule, &ChosenPhoto{}, false)
		require.NoError(t, err)
		assert.Empty(t, page)
		assert.Nil(t, drawn.JPEG)
	}
	alone(show(none), nil)
	// What none of its schedules shows any more doesn't count, nor what another
	// shows than the one asked for
	dev := show(cards)
	require.NoError(t, db.Model(dev).Update("device_config", `{"rotate_schedules":[
		{"id":"00000001","source":"url","url":"http://server/image/gallery","access_token":"x"},
		{"id":"00000002","source":"url","url":"http://server/image/gallery","access_token":"x"}]}`).Error)
	second := "00000002"
	alone(dev, &second)
	_, err = SetScheduleBinding(db, dev.ID, "00000001", model.SourceGallery, nil, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	_, err = SetScheduleBinding(db, dev.ID, second, model.SourceGallery, nil, "", nil, nil, nil, PageChoice{})
	require.NoError(t, err)
	require.NoError(t, db.Model(dev).Updates(map[string]any{"source": model.SourcePage, "page_id": cards.ID}).Error)
	alone(dev, nil)
	// Nor what is kept for a schedule that is on the frame's storage by now
	dev = show(cards)
	require.NoError(t, db.Model(dev).Update("device_config", `{"rotate_schedules":[{"id":"00000001","source":"storage"}]}`).Error)
	first := "00000001"
	alone(dev, nil)
	alone(dev, &first)

	// Around a photo also while the page lacks its source
	dev = show(namedPage(t, db, widget.LayoutPanel, photoItem("photo", nil), model.PageItem{Zone: widget.ZoneBody, Widget: widget.Date}))
	require.NoError(t, db.Where("device_id = ?", dev.ID).Delete(&model.PageSetup{}).Error)
	require.NoError(t, s.PushToDevice(context.Background(), dev.ID, nil, path, PhotoTaken{}))
	left, right := reds(last())
	page, drawn, err := s.PreviewPush(context.Background(), dev.ID, nil, &ChosenPhoto{Key: "panel", Load: func() (image.Image, PhotoTaken, error) { return red, PhotoTaken{}, nil }}, false)
	require.NoError(t, err)
	assert.NotEmpty(t, page)
	preview, err := jpeg.Decode(bytes.NewReader(drawn.JPEG))
	require.NoError(t, err)
	previewLeft, previewRight := reds(preview)
	assert.Less(t, left+right, 1.9)
	assert.InDelta(t, left, previewLeft, 0.1)
	assert.InDelta(t, right, previewRight, 0.1)
	_, _, err = s.PreviewPush(context.Background(), 99, nil, &ChosenPhoto{}, false)
	assert.ErrorIs(t, err, ErrDeviceNotFound)
}

const ownHTML = `<widget id="when" type="core/date" format="2006-01-02"></widget>
<placeholder id="left" label="Left card"></placeholder>
<placeholder id="right" type="core/ha-value" color="red"></placeholder>`

func TestPageOfHTML(t *testing.T) {
	db := setupGoogleDB(t)
	_, err := SavePage(db, 0, "Mine", widget.LayoutHTML, "<p>\n<widget></widget>", nil, nil)
	require.ErrorIs(t, err, ErrInvalidPage)
	assert.ErrorContains(t, err, "line 2")
	// What is on it is in its HTML only
	page, err := SavePage(db, 0, "Mine", widget.LayoutHTML, ownHTML, nil, []model.PageItem{value("sensor.x")})
	require.NoError(t, err)
	page, err = FindPage(db, page.ID)
	require.NoError(t, err)
	assert.Equal(t, ownHTML, page.HTML)
	require.Len(t, page.Items, 3)
	assert.Equal(t, model.PageItem{ID: "left", Zone: widget.ZoneCards, Open: true, Label: "Left card", Settings: map[string]any{}}, page.Items[1])

	hall, study := &model.Device{Name: "Hall"}, &model.Device{Name: "Study"}
	require.NoError(t, db.Create(hall).Error)
	require.NoError(t, db.Create(study).Error)
	set := func(d *model.Device, spots map[string]model.Spot) error {
		_, err := SetDevicePage(db, d.ID, model.SourcePage, PageChoice{ID: &page.ID, Spots: &spots})
		if err == nil {
			err = db.First(d, d.ID).Error
		}
		return err
	}
	on := func(d *model.Device) (out []string) {
		shown, err := PageToShow(db, d)
		require.NoError(t, err)
		assert.Equal(t, page.HTML, shown.HTML)
		for _, item := range shown.Items {
			out = append(out, item.ID+"="+item.Widget)
		}
		return out
	}
	entity := map[string]any{"entity": "sensor.a"}
	require.NoError(t, set(hall, map[string]model.Spot{
		"when": {Settings: map[string]any{"format": "2006"}},
		"left": {Widget: widget.Weather, Settings: map[string]any{"place": map[string]any{"lat": 1.0, "lon": 2.0}}}, "right": {Settings: entity},
	}))
	assert.Equal(t, []string{"when=core/date", "left=core/weather", "right=core/ha-value"}, on(hall))
	// Another frame has others there, or nothing yet
	require.NoError(t, set(study, map[string]model.Spot{"right": {Widget: widget.HATodo, Settings: map[string]any{"entity": "todo.a"}}}))
	assert.Equal(t, []string{"when=core/date", "left=", "right=core/ha-todo"}, on(study))
	shown, err := PageToShow(db, study)
	require.NoError(t, err)
	drawn := WidgetPage(shown)
	assert.Equal(t, map[string]string{"left": "Left card"}, drawn.Vacant)
	assert.Len(t, drawn.Items, 2)
	unfinished, err := Unfinished(db, page, *study)
	require.NoError(t, err)
	assert.False(t, unfinished, "a place can stay empty")
	assert.ErrorIs(t, set(study, map[string]model.Spot{"left": {Widget: "ada/clock"}}), ErrInvalidPage)

	// Another widget where frames had settings for the one that was there; what
	// they put there themselves stays
	page, err = SavePage(db, page.ID, "Mine", widget.LayoutHTML, strings.NewReplacer(
		`core/date" format="2006-01-02"`, `core/ha-todo"`, "core/ha-value", "core/ha-chart").Replace(ownHTML), nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "when", page.Items[0].ID, "as it is in the HTML")
	setups, err := PageSetupsFor(db, []uint{hall.ID, study.ID})
	require.NoError(t, err)
	assert.NotContains(t, setups[hall.ID][0].Spots, "when")
	assert.NotContains(t, setups[hall.ID][0].Spots, "right")
	assert.Equal(t, widget.Weather, setups[hall.ID][0].Spots["left"].Widget)
	assert.Equal(t, widget.HATodo, setups[study.ID][0].Spots["right"].Widget)
}

// Turned off on a frame was the widget, not the place.
func TestForgetWhatWasTurnedOff(t *testing.T) {
	db := setupGoogleDB(t)
	page, err := SavePage(db, 0, "Mine", widget.LayoutHTML, `<widget id="a" type="core/date"></widget><placeholder id="b" type="core/date"></placeholder>`, nil, nil)
	require.NoError(t, err)
	off := model.Spot{Widget: model.NoWidget}
	require.NoError(t, db.Create(&model.PageSetup{DeviceID: 1, PageID: page.ID, Spots: map[string]model.Spot{"a": off, "b": off}}).Error)
	_, err = SavePage(db, page.ID, "Mine", widget.LayoutHTML, `<widget id="a" type="core/weather"></widget><placeholder id="b" type="core/weather"></placeholder>`, nil, nil)
	require.NoError(t, err)
	setups, err := PageSetupsFor(db, []uint{1})
	require.NoError(t, err)
	assert.Equal(t, map[string]model.Spot{"b": off}, setups[1][0].Spots)
}

// From one of the other layouts, with what frames have on it.
func TestPageGoesOnAsHTML(t *testing.T) {
	db := setupGoogleDB(t)
	// IDs made here can start with a digit
	page, err := SavePage(db, 0, "Day", widget.LayoutDashboard, "", nil, []model.PageItem{value(""), {ID: "7bc", Zone: "cards", Widget: widget.Date}})
	require.NoError(t, err)
	frame := &model.Device{Name: "Hall"}
	require.NoError(t, db.Create(frame).Error)
	spots := map[string]model.Spot{page.Items[0].ID: {Settings: map[string]any{"entity": "sensor.a"}}}
	_, err = SetDevicePage(db, frame.ID, model.SourcePage, PageChoice{ID: &page.ID, Spots: &spots})
	require.NoError(t, err)
	html, err := PageMarkup(db, page.Layout, nil, page.Items)
	require.NoError(t, err)
	_, err = SavePage(db, page.ID, page.Name, widget.LayoutHTML, html, nil, nil)
	require.NoError(t, err)
	require.NoError(t, db.First(frame, frame.ID).Error)
	shown, err := PageToShow(db, frame)
	require.NoError(t, err)
	require.Len(t, shown.Items, 2)
	assert.Equal(t, "sensor.a", shown.Items[0].Settings["entity"])

	// And back to cards: its HTML goes
	back, err := SavePage(db, page.ID, page.Name, widget.LayoutDashboard, html, nil, shown.Items)
	require.NoError(t, err)
	assert.Empty(t, back.HTML)
	again, err := FindPage(db, page.ID)
	require.NoError(t, err)
	assert.Empty(t, again.HTML)
}

// A preview has what a frame would: in the places it is given.
func TestPreviewItemsOfHTML(t *testing.T) {
	db := setupGoogleDB(t)
	page, err := CheckedPage(db, widget.LayoutHTML, ownHTML, nil, nil)
	require.NoError(t, err)
	assert.Len(t, page.Items, 3)
	page, err = CheckedPage(db, widget.LayoutHTML, ownHTML, nil, []model.PageItem{
		{ID: "left", Zone: "x", Widget: widget.Date, Color: "blue"}, {ID: "gone", Widget: widget.Date}, {ID: "right"}})
	require.NoError(t, err)
	require.Len(t, page.Items, 2)
	assert.Equal(t, widget.Date, page.Items[0].Widget)
	assert.Empty(t, page.Items[0].Color, "its looks are the page's")
	assert.Equal(t, "red", page.Items[1].Color)
	assert.Equal(t, map[string]string{"right": "right"}, WidgetPage(page).Vacant)
}

// A page's own settings are checked, and a frame can have others.
func TestPagesOwnSettings(t *testing.T) {
	db := setupGoogleDB(t)
	on := func(value any) map[string]any { return map[string]any{"backdrop": value} }
	photo := model.PageItem{ID: "photo", Zone: widget.ZonePhoto, Widget: widget.Photo}
	_, err := SavePage(db, 0, "Mine", widget.LayoutOverlay, "", on("Dim"), []model.PageItem{photo})
	assert.ErrorContains(t, err, "Backdrop behind the text: none of None, Light")
	page, err := SavePage(db, 0, "Mine", widget.LayoutOverlay, "", map[string]any{"backdrop": "Light", "other": 1}, []model.PageItem{photo})
	require.NoError(t, err)
	page, err = FindPage(db, page.ID)
	require.NoError(t, err)
	assert.Equal(t, on("Light"), page.Settings)

	page.Items[0].Settings = map[string]any{"photos": map[string]any{"source": "gallery"}}
	spot := func(value any) map[string]model.Spot {
		return map[string]model.Spot{model.WholePage: {Settings: on(value)}}
	}
	_, err = checkedSpots(db, page, spot("Dim"))
	assert.ErrorIs(t, err, ErrInvalidPage)
	spots, err := checkedSpots(db, page, map[string]model.Spot{model.WholePage: {Settings: map[string]any{"backdrop": nil, "other": 1}}})
	require.NoError(t, err)
	assert.Empty(t, spots, "as the page has it")
	spots, err = checkedSpots(db, page, spot("None"))
	require.NoError(t, err)
	assert.Equal(t, spot("None"), spots)
	shown, _ := SetUp(page, spots)
	assert.Equal(t, on("None"), shown.Settings)
	assert.Equal(t, on("Light"), page.Settings, "the page stays")
	shown, _ = SetUp(page, nil)
	assert.Equal(t, on("Light"), shown.Settings)

	// Going on as HTML keeps what was chosen, and what frames have
	html, err := PageMarkup(db, page.Layout, page.Settings, page.Items)
	require.NoError(t, err)
	page, err = SavePage(db, page.ID, "Mine", widget.LayoutHTML, html, on("Strong"), nil)
	require.NoError(t, err)
	assert.Empty(t, page.Settings, "they are in the HTML")
	assert.Equal(t, "Light", widget.PageSettings(page.Layout, page.HTML)[0].Default)
	shown, _ = SetUp(page, spots)
	drawn := WidgetPage(shown)
	assert.Equal(t, on("None"), drawn.Settings)
}

// An option that is gone doesn't keep a frame from being set up again.
func TestForgetWhatCanNoLongerBeChosen(t *testing.T) {
	db := setupGoogleDB(t)
	source := `<setting id="tone" type="choice" label="Tone" options="Warm, %s"></setting><setting id="large" type="switch" label="Large"></setting>`
	page, err := SavePage(db, 0, "Mine", widget.LayoutHTML, fmt.Sprintf(source, "Cool"), nil, nil)
	require.NoError(t, err)
	chosen := func(settings map[string]any) map[string]model.Spot {
		return map[string]model.Spot{model.WholePage: {Settings: settings}}
	}
	for id, settings := range map[uint]map[string]any{1: {"tone": "Cool", "large": true}, 2: {"tone": "Cool"}, 3: {"tone": "Warm"}} {
		require.NoError(t, db.Create(&model.PageSetup{DeviceID: id, PageID: page.ID, Spots: chosen(settings)}).Error)
	}
	page, err = SavePage(db, page.ID, "Mine", widget.LayoutHTML, fmt.Sprintf(source, "Neutral"), nil, nil)
	require.NoError(t, err)
	setups, err := PageSetupsFor(db, []uint{1, 2, 3})
	require.NoError(t, err)
	assert.Equal(t, chosen(map[string]any{"large": true}), setups[1][0].Spots)
	assert.Empty(t, setups[2][0].Spots)
	assert.Equal(t, chosen(map[string]any{"tone": "Warm"}), setups[3][0].Spots)
	_, err = checkedSpots(db, page, setups[1][0].Spots)
	assert.NoError(t, err)

	// Nor comes one back with a setting that was gone
	for _, html := range []string{`<setting id="tone" type="choice" label="Tone" options="Warm, Cool"></setting>`, "<p>Hi</p>"} {
		_, err = SavePage(db, page.ID, "Mine", widget.LayoutHTML, html, nil, nil)
		require.NoError(t, err)
		setups, err = PageSetupsFor(db, []uint{1, 3})
		require.NoError(t, err)
		assert.Empty(t, setups[1][0].Spots)
		assert.Equal(t, html == "<p>Hi</p>", len(setups[3][0].Spots) == 0)
	}
}
