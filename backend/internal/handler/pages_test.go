package handler

import (
	"bytes"
	"fmt"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant/hatest"
)

const pagesPath = "/api/pages"

func dashboard(items ...map[string]any) map[string]any {
	if items == nil {
		items = []map[string]any{}
	}
	return map[string]any{"name": "Morning", "layout": "dashboard", "items": items}
}

func (a *testApp) page(body map[string]any) model.Page {
	a.t.Helper()
	rec := a.admin(http.MethodPost, pagesPath, body)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeJSON[model.Page](a.t, rec)
}

// home connects the server to a Home Assistant.
func (a *testApp) home(answers map[string]string) *hatest.Home {
	home := hatest.New(a.t, answers)
	require.NoError(a.t, a.settings.Set("home_assistant_url", home.Server.URL))
	require.NoError(a.t, a.settings.Set("home_assistant_token", hatest.Token))
	return home
}

// noPages deletes those the server comes with.
func (a *testApp) noPages() {
	a.t.Helper()
	for id := 1; id <= 3; id++ {
		require.Equal(a.t, http.StatusOK, a.admin(http.MethodDelete, fmt.Sprintf("%s/%d", pagesPath, id), nil).Code)
	}
	require.Equal(a.t, "[]\n", a.admin(http.MethodGet, pagesPath, nil).Body.String())
}

// The pages the server comes with look as the frame's own settings made a
// photo look, so nothing changes for a frame moved to them.
func TestDefaultPages(t *testing.T) {
	a := newTestApp(t)
	pages, err := service.Pages(a.db)
	require.NoError(t, err)
	require.Len(t, pages, 3)
	assert.Equal(t, "Day at a glance", pages[0].Name)
	assert.Len(t, pages[0].Items, 5)
	pages = append(pages[1:], pages[0])
	d := model.Device{ShowDate: true, ShowPhotoDate: true, ShowWeather: true, ShowCalendar: true, WeatherLat: 1, WeatherLon: 2}
	zones := func(page widget.Page) map[string][]string {
		out := map[string][]string{}
		for _, item := range page.Items {
			if item.Widget.ID != widget.Photo {
				out[item.Zone] = append(out[item.Zone], item.Widget.ID)
			}
		}
		return out
	}
	for _, c := range []struct {
		page          model.Page
		layout        string
		width, height int
	}{
		{pages[0], widget.LayoutOverlay, 800, 480}, {pages[0], widget.LayoutOverlay, 480, 800},
		{pages[1], widget.LayoutPanel, 800, 480}, {pages[1], widget.LayoutStrip, 480, 800},
	} {
		d.Layout = c.layout
		shown := service.WidgetPage(&c.page).Turned(c.width, c.height)
		assert.Equal(t, c.layout, shown.Layout)
		assert.Equal(t, zones(service.ClassicPage(&d)), zones(shown))
	}
	for _, page := range pages {
		// As they are, they can be saved
		body := map[string]any{"name": page.Name, "layout": page.Layout, "items": page.Items}
		assert.Equal(t, http.StatusOK, a.admin(http.MethodPut, fmt.Sprintf("%s/%d", pagesPath, page.ID), body).Code)
	}
}

func spots(id, key string, value any) map[string]any {
	return map[string]any{id: map[string]any{"settings": map[string]any{key: value}}}
}

func TestPagesAPI(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Source: model.SourceGallery})
	other, _ := a.device(model.Device{Name: "Study"})
	a.noPages()
	value := map[string]any{"id": "a", "zone": "cards", "widget": "core/ha-value", "size": "wide", "color": "red", "text_color": "white", "accent_color": "#8ecae6",
		"settings": map[string]any{"entity": "sensor.a", "title": "Attic"}}
	page := a.page(dashboard(value))
	one := fmt.Sprintf("%s/%d", pagesPath, page.ID)

	rec := a.admin(http.MethodPut, one, map[string]any{"name": "Evening", "layout": "dashboard", "items": []any{value}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	type listed struct {
		model.Page
		Devices []struct {
			Name       string
			Unfinished bool
		}
	}
	list := func() []listed { return decodeJSON[[]listed](t, a.admin(http.MethodGet, pagesPath, nil)) }
	require.Len(t, list(), 1)
	assert.Equal(t, "Evening", list()[0].Name)
	assert.Equal(t, map[string]any{"title": "Attic"}, list()[0].Items[0].Settings, "what it shows is up to each frame")
	assert.Equal(t, "red", list()[0].Items[0].Color)
	assert.Equal(t, []string{"white", "#8ecae6"}, []string{list()[0].Items[0].Text, list()[0].Items[0].Accent})
	assert.Contains(t, a.admin(http.MethodGet, pagesPath, nil).Body.String(), `"devices":[]`)

	// Clients read settings without looking whether there are any
	bare := a.admin(http.MethodPost, pagesPath, dashboard(map[string]any{"zone": "start", "widget": "core/date"}))
	assert.Contains(t, bare.Body.String(), `"settings":{}`)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPost, pagesPath, map[string]any{"name": "x", "layout": "grid"}).Code)
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodPut, pagesPath+"/999", dashboard()).Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, pagesPath, nil, "").Code)

	// As the source of a frame; a client that doesn't know of pages leaves it
	device := fmt.Sprintf("/api/devices/%d", d.ID)
	put := func(path string, body map[string]any) int { return a.admin(http.MethodPut, path, body).Code }
	on := func(page any, spots any) map[string]any {
		return map[string]any{"name": "Hall", "source": "page", "page_id": page, "page_spots": spots}
	}
	assert.Equal(t, http.StatusBadRequest, put(device, map[string]any{"name": "Renamed", "source": "page"}))
	assert.Equal(t, http.StatusNotFound, put(device, map[string]any{"name": "Renamed", "source": "page", "page_id": 999}))
	bad := on(page.ID, spots("a", "entity", "nothing"))
	bad["name"] = "Renamed"
	assert.Equal(t, http.StatusBadRequest, put(device, bad))
	assert.Equal(t, "Hall", a.reload(d).Name, "nothing changed")
	assert.Equal(t, http.StatusNotFound, put("/api/devices/999", on(page.ID, nil)))
	assert.Equal(t, http.StatusOK, put(device, on(page.ID, spots("a", "entity", "sensor.hall"))))
	assert.Equal(t, http.StatusOK, put(device, map[string]any{"name": "Hall", "source": "page"}))
	assert.Equal(t, page.ID, *a.reload(d).PageID)

	// And of a schedule of another, with its own on it
	schedule := schedulePath(other, morningID)
	assert.Equal(t, http.StatusBadRequest, put(schedule, map[string]any{"source": "page"}))
	assert.Equal(t, http.StatusNotFound, put(schedule, map[string]any{"source": "page", "page_id": 999}))
	assert.Equal(t, http.StatusBadRequest, put(schedule, on(page.ID, map[string]any{})), "no entity")
	assert.Empty(t, a.bindings(other))
	assert.Equal(t, http.StatusOK, put(schedule, on(page.ID, spots("a", "entity", "sensor.study"))))
	assert.Equal(t, page.ID, *a.bindings(other)[0].PageID)
	require.Len(t, list()[0].Devices, 2)
	assert.Equal(t, "Study", list()[0].Devices[1].Name)
	devices := decodeJSON[[]model.Device](t, a.admin(http.MethodGet, "/api/devices", nil))
	assert.Equal(t, "sensor.hall", devices[0].PageSetups[0].Spots["a"].Settings["entity"])
	assert.Equal(t, "sensor.study", devices[1].PageSetups[0].Spots["a"].Settings["entity"])
	assert.Equal(t, morningID, devices[1].PageSetups[0].ScheduleID)

	// A widget added later: the frames that need setting up are named
	assert.False(t, list()[0].Devices[0].Unfinished)
	more := map[string]any{"zone": "cards", "widget": "core/ha-value"}
	require.Equal(t, http.StatusOK, put(one, map[string]any{"name": "Evening", "layout": "dashboard", "items": []any{value, more}}))
	assert.True(t, list()[0].Devices[0].Unfinished)

	rec = a.admin(http.MethodDelete, one, nil)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"in_use"`)
	assert.Contains(t, rec.Body.String(), "Hall")
	assert.Equal(t, http.StatusOK, put(schedule, map[string]any{"source": ""}))
	assert.Empty(t, a.bindings(other))
	assert.Equal(t, http.StatusOK, put(device, map[string]any{"name": "Hall", "source": "gallery"}))
	assert.Equal(t, page.ID, *a.reload(d).PageID, "remembered")
	assert.Equal(t, http.StatusOK, a.admin(http.MethodDelete, one, nil).Code)
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodDelete, one, nil).Code)
}

// Looking at the pages takes nothing from a frame that only remembers one.
func TestListingPagesChangesNothing(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", DeviceConfig: `{"rotate_schedules":[{"id":"` + morningID + `","source":"storage"}]}`})
	page := uint(1)
	require.NoError(t, a.db.Model(d).Updates(map[string]any{"source": "page", "page_id": page}).Error)
	require.NoError(t, a.db.Create(&model.DeviceScheduleBinding{DeviceID: d.ID, ScheduleID: morningID, Source: "page", PageID: &page}).Error)
	body := a.admin(http.MethodGet, pagesPath, nil).Body.String()
	assert.NotContains(t, body, "Hall", "it shows its own pictures")
	assert.Equal(t, "page", a.reload(d).Source)
	assert.Len(t, a.bindings(d), 1)

	// Nor is a page unfinished for what a schedule only remembers of it
	hall := a.page(dashboard(map[string]any{"id": "a", "zone": "cards", "widget": "core/ha-value"}))
	e, _ := a.device(model.Device{Host: "study.local", DeviceConfig: `{"rotate_schedules":[{"id":"` + morningID + `","source":"storage"},
		{"id":"11111111","source":"url","url":"http://server/image"}]}`})
	require.NoError(t, a.db.Model(e).Update("name", "").Error)
	require.NoError(t, a.db.Create(&model.DeviceScheduleBinding{DeviceID: e.ID, ScheduleID: morningID, Source: "page", PageID: &hall.ID}).Error)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(e, "11111111"),
		map[string]any{"source": "page", "page_id": hall.ID, "page_spots": spots("a", "entity", "sensor.a")}).Code)
	body = a.admin(http.MethodGet, pagesPath, nil).Body.String()
	assert.Contains(t, body, `"name":"study.local"`)
	assert.NotContains(t, body, "unfinished")
}

// An album a frame has on its page can't be deleted, and the answer names the
// frame.
func TestAlbumOnAPage(t *testing.T) {
	a := newTestApp(t)
	rec := a.admin(http.MethodPost, "/api/gallery/albums", map[string]any{"name": "Trips"})
	require.Less(t, rec.Code, 300, rec.Body.String())
	album := decodeJSON[struct{ ID uint }](t, rec)
	d, _ := a.device(model.Device{Name: "Hall"})
	page := a.page(dashboard(map[string]any{"id": "a", "zone": "cards", "widget": "core/photo"}))
	device := fmt.Sprintf("/api/devices/%d", d.ID)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, device, map[string]any{"name": "Hall", "source": "page", "page_id": page.ID,
		"page_spots": spots("a", "photos", map[string]any{"source": "gallery", "album_ids": []uint{album.ID}})}).Code)
	path := fmt.Sprintf("/api/gallery/albums/%d", album.ID)
	rec = a.admin(http.MethodDelete, path, nil)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), `"name":"Hall"`)
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, device, map[string]any{"name": "Hall", "source": "gallery"}).Code)
	assert.Equal(t, http.StatusOK, a.admin(http.MethodDelete, path, nil).Code)
	devices := a.admin(http.MethodGet, "/api/devices", nil).Body.String()
	assert.NotContains(t, devices, "album_ids", "nor remembered")
}

func TestWidgetsAPI(t *testing.T) {
	a := newTestApp(t)
	rec := a.admin(http.MethodGet, "/api/widgets", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	got := decodeJSON[struct {
		Widgets []struct{ ID string }
		Layouts []struct {
			ID    string
			Photo bool
			Sizes map[string]string
		}
	}](t, rec)
	assert.Equal(t, "core/photo", got.Widgets[0].ID)
	assert.Equal(t, "dashboard", got.Layouts[0].ID)
	assert.False(t, got.Layouts[0].Photo)
	assert.Equal(t, "card", got.Layouts[0].Sizes["cards"])
	assert.NotContains(t, rec.Body.String(), "<script", "not their code")
}

func TestEntitiesAPI(t *testing.T) {
	a := newTestApp(t)
	const path = "/api/home-assistant/entities"
	assert.JSONEq(t, `{"connected":false,"entities":[]}`, a.admin(http.MethodGet, path, nil).Body.String())

	home := a.home(map[string]string{"/api/states": `[
		{"entity_id":"sensor.b","state":"1","attributes":{"friendly_name":"Attic"}},
		{"entity_id":"camera.a","state":"idle","attributes":{"access_token":"secret","friendly_name":"Door"}},
		{"entity_id":"sensor.a","state":"2"}]`})
	assert.JSONEq(t, `{"connected":true,"entities":[{"id":"sensor.b","name":"Attic"},{"id":"camera.a","name":"Door"},{"id":"sensor.a","name":"sensor.a"}]}`,
		a.admin(http.MethodGet, path, nil).Body.String())
	assert.JSONEq(t, `{"connected":true,"entities":[{"id":"camera.a","name":"Door"}]}`,
		a.admin(http.MethodGet, path+"?domain=camera,image", nil).Body.String())
	home.Down(true)
	assert.Equal(t, http.StatusBadGateway, a.admin(http.MethodGet, path, nil).Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, path, nil, "").Code)
}

func TestPreviewOfAPage(t *testing.T) {
	needsChrome(t)
	a := newTestApp(t)
	a.home(map[string]string{
		"/api/config":          `{"time_zone":"Asia/Taipei"}`,
		"/api/states/sensor.a": `{"entity_id":"sensor.a","state":"17.3","attributes":{"friendly_name":"Attic","unit_of_measurement":"°C"}}`,
	})
	ask := func(items ...map[string]any) (said string) {
		rec := a.admin(http.MethodPost, "/api/layout-preview", map[string]any{
			"width": 800, "height": 480, "display_type": "bwry", "fresh": true, "page": dashboard(items...)})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		got := decodeJSON[struct {
			Image []byte
			Old   *bool
			Boxes []struct{ Text string }
		}](t, rec)
		assert.Equal(t, "image/jpeg", http.DetectContentType(got.Image))
		require.NotNil(t, got.Old)
		assert.False(t, *got.Old)
		assert.Len(t, got.Boxes, len(items))
		for _, box := range got.Boxes {
			said += box.Text + "\n"
		}
		return said
	}
	said := ask(map[string]any{"zone": "cards", "widget": "core/ha-value", "settings": map[string]any{"entity": "sensor.a"}},
		map[string]any{"zone": "cards", "widget": "core/ha-todo"})
	assert.Contains(t, said, "17.3", "what it shows now")
	assert.Contains(t, said, "Milk", "an example until it has a list")
	ask()
	rec := a.admin(http.MethodPost, "/api/layout-preview", map[string]any{"width": 800, "height": 480,
		"page": dashboard(map[string]any{"zone": "cards", "widget": "ada/none"})})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestPreviewWithAChosenPhoto(t *testing.T) {
	needsChrome(t)
	a := newTestApp(t)
	a.uploadPhoto(80, 48)
	var img model.Image
	require.NoError(t, a.db.First(&img).Error)
	key := a.agent()
	page := dashboard(map[string]any{"id": "a", "zone": "cards", "widget": "core/photo"}, map[string]any{"id": "b", "zone": "cards", "widget": "core/date"})
	look := func(token string, image uint, item string) int {
		return a.request(http.MethodPost, "/api/layout-preview", map[string]any{
			"width": 800, "height": 480, "page": page, "image_id": image, "item": item}, token).Code
	}
	assert.Equal(t, http.StatusOK, look(a.token, img.ID, "a"))
	assert.Equal(t, http.StatusBadRequest, look(a.token, img.ID, "b"), "not a photo")
	page["items"] = append(page["items"].([]map[string]any), map[string]any{"zone": "cards", "widget": "core/photo"})
	assert.Equal(t, http.StatusBadRequest, look(a.token, img.ID, ""), "nor one that isn't named")
	assert.Equal(t, http.StatusNotFound, look(a.token, 99, "a"))
	assert.Equal(t, http.StatusForbidden, look(key, img.ID, "a"), "only examples")

	gone := model.Image{Source: model.SourceGallery, FilePath: filepath.Join(t.TempDir(), "gone.jpg")}
	require.NoError(t, a.db.Create(&gone).Error)
	assert.Equal(t, http.StatusNotFound, look(a.token, gone.ID, "a"))
}

func TestPageOfHTMLAPI(t *testing.T) {
	a := newTestApp(t)
	rec := a.admin(http.MethodPost, pagesPath+"/html", dashboard(map[string]any{"id": "a", "zone": "cards", "widget": "core/date"}))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	html := decodeJSON[map[string]string](t, rec)["html"]
	assert.Contains(t, html, `<widget type="core/date" class="a" id="a"`)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPost, pagesPath+"/html", map[string]any{"layout": "grid"}).Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodPost, pagesPath+"/html", nil, "").Code)

	html = strings.Replace(html, "</section>", `<placeholder id="b" label="More"></placeholder></section>`, 1)
	page := a.page(map[string]any{"name": "Mine", "layout": "html", "html": html})
	assert.Equal(t, html, page.HTML)
	require.Len(t, page.Items, 2)
	assert.True(t, page.Items[1].Open)
	rec = a.admin(http.MethodPost, pagesPath, map[string]any{"name": "x", "layout": "html", "html": "<script></script>"})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"Line 1: `)

	needsChrome(t)
	type preview struct {
		Items []model.PageItem
		Boxes []struct {
			Item int
			ID   string
		}
		Unseen []string
	}
	look := func(items any) preview {
		rec := a.admin(http.MethodPost, "/api/layout-preview", map[string]any{"width": 800, "height": 480,
			"page": map[string]any{"layout": "html", "html": html, "items": items}})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeJSON[preview](t, rec)
	}
	got := look(nil)
	require.Len(t, got.Boxes, 2)
	assert.Equal(t, "b", got.Boxes[1].ID)
	assert.Equal(t, 1, got.Boxes[1].Item, "an empty place can be picked")
	got = look([]any{map[string]any{"id": "b", "widget": "core/date"}})
	require.Len(t, got.Items, 1)
	require.Len(t, got.Boxes, 1)
	assert.Equal(t, 0, got.Boxes[0].Item)
	assert.Empty(t, got.Unseen)
	html = `<div><widget type="core/date"></widget><widget type="core/weather" form="strip"></widget></div>`
	assert.Equal(t, []string{"date"}, look(nil).Unseen, "a card without a height")
}

func TestServePageWithoutAPhoto(t *testing.T) {
	requireConverter(t)
	needsChrome(t)
	a := newTestApp(t)
	home := a.home(map[string]string{
		"/api/config":          `{"time_zone":"Asia/Taipei"}`,
		"/api/states/sensor.a": `{"entity_id":"sensor.a","state":"17.3","attributes":{"friendly_name":"Attic"}}`,
	})
	// No photo source is needed
	d, token := a.device(model.Device{Name: "Hall", Width: 800, Height: 480, DisplayType: "spectra6"})
	page := a.page(dashboard(map[string]any{"id": "a", "zone": "cards", "widget": "core/ha-value"}))
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID),
		map[string]any{"source": "page", "page_id": page.ID, "page_spots": spots("a", "entity", "sensor.a")}).Code)
	get := func(headers ...string) (int, http.Header, int) {
		rec := a.request(http.MethodGet, "/image", nil, token, headers...)
		return rec.Code, rec.Header(), rec.Body.Len()
	}
	code, _, _ := get()
	assert.Equal(t, http.StatusBadRequest, code, "a schedule without the page")

	morning := []string{"X-Rotation-Schedule", morningID}
	code, first, size := get(morning...)
	require.Equal(t, http.StatusOK, code)
	assert.NotZero(t, size)
	assert.Equal(t, fmt.Sprintf("page-%d", page.ID), first.Get("X-Image-Id"))
	assert.NotEmpty(t, first.Get("X-Thumbnail-URL"))
	assert.NotNil(t, a.pictureAt(d))
	_, photo := a.photo(d)
	assert.False(t, photo, "none to preview other settings on")
	tag := first.Get("ETag")
	require.NotEmpty(t, tag)

	// The same again: the panel needs no refresh
	again := append(morning, "If-None-Match", tag)
	code, _, size = get(again...)
	assert.Equal(t, http.StatusNotModified, code)
	assert.Zero(t, size)

	// But a frame takes settings with a picture only
	require.NoError(t, a.db.Model(&model.Device{}).Where("id = ?", d.ID).
		Updates(map[string]any{"device_config": `{"rotate_schedules":[]}`, "config_last_updated": 2000}).Error)
	code, header, _ := get(append(again, "X-Config-Last-Updated", "1000", "X-Config-Format", "2")...)
	assert.Equal(t, http.StatusOK, code)
	assert.NotEmpty(t, header.Get("X-Config-Payload"))

	home.Set("/api/states/sensor.a", `{"entity_id":"sensor.a","state":"18.1","attributes":{"friendly_name":"Attic"}}`)
	code, header, _ = get(again...)
	assert.Equal(t, http.StatusOK, code)
	assert.NotEqual(t, tag, header.Get("ETag"))
}

// Two photos from the gallery on one page: the frame's own source isn't asked.
func TestServePageWithPhotos(t *testing.T) {
	requireConverter(t)
	needsChrome(t)
	a := newTestApp(t)
	d, token := a.device(model.Device{Name: "Hall", Width: 800, Height: 480, DisplayType: "spectra6", Source: model.SourcePage})
	photo := func(id, zone string) map[string]any {
		return map[string]any{"id": id, "zone": zone, "widget": "core/photo"}
	}
	from := func(source string) any {
		return map[string]any{"settings": map[string]any{"photos": map[string]any{"source": source}}}
	}
	show := func(page model.Page, spots map[string]any) {
		require.Equal(t, http.StatusOK, a.admin(http.MethodPut, fmt.Sprintf("/api/devices/%d", d.ID),
			map[string]any{"name": "Hall", "source": "page", "page_id": page.ID, "page_spots": spots}).Code)
	}
	require.Equal(t, http.StatusNotFound, a.request(http.MethodGet, "/image", nil, token).Code, "no page chosen")
	page := a.page(dashboard(photo("a", "cards"), photo("b", "cards")))
	show(page, map[string]any{"a": from("gallery"), "b": from("gallery")})
	a.uploadPhoto(80, 48)
	a.uploadPhoto(90, 48)

	rec := a.request(http.MethodGet, "/image", nil, token)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, fmt.Sprintf("page-%d", page.ID), rec.Header().Get("X-Image-Id"))
	assert.Eventually(t, func() bool {
		var shown int64
		a.db.Model(&model.DeviceHistory{}).Where("device_id = ?", d.ID).Distinct("image_id").Count(&shown)
		return shown == 2
	}, 5*time.Second, 20*time.Millisecond)

	// Without the photo it lies on there is nothing to send
	panel := a.page(map[string]any{"name": "Panel", "layout": "side_panel", "items": []any{photo("a", "photo")}})
	show(panel, map[string]any{"a": from("immich")})
	assert.Equal(t, http.StatusNotFound, a.request(http.MethodGet, "/image", nil, token).Code)
}

var routesForAgents = []string{
	"GET /api/widgets", "GET /api/pages", "GET /api/pages/frames", "POST /api/pages", "POST /api/pages/html", "PUT /api/pages/:id",
	"POST /api/layout-preview",
	"GET /api/pages/choices", "PUT /api/pages/:id/frames/:frame", "GET /api/home-assistant/entities", "GET /api/weather/places",
	"GET /api/widgets/installed", "POST /api/widgets/try", "POST /api/widgets/install", "GET /api/widgets/:author/:name/zip",
}

// reached is what a key can do of all there is: a new route is not for an
// agent unless it is added to the list.
func (a *testApp) reached(key string) []string {
	out := []string{}
	for _, route := range a.e.Routes() {
		path := strings.NewReplacer(":author", "core", ":name", "date", ":id", "999", ":sid", "aaaaaaaa", ":source", "gallery", ":session", "x", ":frame", "999", "*", "x").Replace(route.Path)
		if strings.HasPrefix(route.Method, "echo") {
			continue // What answers where there is no route
		}
		if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/image") && !strings.HasPrefix(path, "/served") {
			continue
		}
		if a.request(route.Method, path, nil, "").Code != http.StatusUnauthorized {
			continue // Open to all
		}
		if path == "/api/auth/login" {
			continue // Open, and refuses nobody's password
		}
		if code := a.request(route.Method, path, nil, key).Code; code != http.StatusForbidden {
			out = append(out, route.Method+" "+route.Path)
		}
	}
	return out
}

// An agent's key reaches pages, widgets and what frames show, and nothing else.
func TestKeyForAnAgent(t *testing.T) {
	a := newTestApp(t)
	key := a.agent()
	for _, bad := range []map[string]any{{"scope": "all"}, {"scope": "agent", "device_id": 1}} {
		assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPost, "/api/auth/tokens", bad).Code, bad)
	}

	assert.ElementsMatch(t, routesForAgents, a.reached(key))

	rec := a.request(http.MethodPost, pagesPath, map[string]any{"name": "Mine", "layout": "html", "html": "<p>Hi</p>"}, key)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, a.request(http.MethodGet, pagesPath, nil, key).Body.String(), `"Mine"`)
	_, frame := a.device(model.Device{Name: "Hall", Host: "192.0.2.7", Width: 800, Height: 480, Orientation: "portrait", DisplayType: "bw"})
	frames := a.request(http.MethodGet, pagesPath+"/frames", nil, key).Body.String()
	assert.Contains(t, frames, `"name":"Hall","width":480,"height":800,"display_type":"bw"`)
	assert.NotContains(t, frames, "192.0.2.7")
	assert.Equal(t, http.StatusForbidden, a.request(http.MethodGet, pagesPath, nil, frame).Code, "a frame's key")
}

// Nor do its previews show what there is at home, also if one was just drawn.
func TestPreviewForAnAgent(t *testing.T) {
	needsChrome(t)
	a := newTestApp(t)
	a.home(map[string]string{
		"/api/config":          `{"time_zone":"Asia/Taipei"}`,
		"/api/states/sensor.a": `{"entity_id":"sensor.a","state":"17.3","attributes":{"friendly_name":"Attic","unit_of_measurement":"°C"}}`,
	})
	a.uploadPhoto(80, 48)
	key := a.agent()
	look := func(token string) (said string, picture []byte) {
		rec := a.request(http.MethodPost, "/api/layout-preview", map[string]any{"width": 800, "height": 480, "page": dashboard(
			map[string]any{"id": "a", "zone": "cards", "widget": "core/ha-value", "settings": map[string]any{"entity": "sensor.a"}},
			map[string]any{"id": "b", "zone": "cards", "widget": "core/photo", "settings": map[string]any{"photos": map[string]any{"source": "gallery"}}},
		)}, token)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		got := decodeJSON[struct {
			Image []byte
			Boxes []struct{ Text string }
		}](t, rec)
		require.Len(t, got.Boxes, 2)
		return got.Boxes[0].Text, got.Image
	}
	mine, photo := look(a.token)
	assert.Contains(t, mine, "17.3")
	said, example := look(key)
	assert.NotContains(t, said, "17.3")
	assert.NotContains(t, said, "Attic")
	assert.Contains(t, said, "°C", "an example")
	// Where the photo is, in the middle of the second card
	at := func(raw []byte) color.Color {
		img, err := jpeg.Decode(bytes.NewReader(raw))
		require.NoError(t, err)
		return img.At(600, 100)
	}
	assert.NotEqual(t, at(photo), at(example))
	mine, _ = look(a.token)
	assert.Contains(t, mine, "17.3")

	// An album that isn't there is an error to the owner only
	card := map[string]any{"id": "b", "zone": "cards", "widget": "core/photo",
		"settings": map[string]any{"photos": map[string]any{"source": "gallery", "album_ids": []int{77}}}}
	page := map[string]any{"layout": "html", "html": `<widget id="b" type="core/photo"></widget>`, "items": []any{card}}
	ask := func(token, path string, body any) *httptest.ResponseRecorder {
		return a.request(http.MethodPost, path, body, token)
	}
	preview := map[string]any{"width": 800, "height": 480, "page": page}
	assert.Equal(t, http.StatusBadRequest, ask(a.token, "/api/layout-preview", preview).Code)
	for path, body := range map[string]any{"/api/layout-preview": preview, pagesPath + "/html": dashboard(card), pagesPath: dashboard(card)} {
		rec := ask(key, path, body)
		assert.Equal(t, http.StatusOK, rec.Code, path)
		assert.NotContains(t, rec.Body.String(), "album_ids", path)
	}
	// Nor can one be written into a page for all to read
	rec := ask(a.token, pagesPath, map[string]any{"name": "x", "layout": "html", "html": `<widget type="core/ha-value" entity="sensor.a"></widget>`})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

// Clients learn what there is to set for a page as a whole.
func TestPageHasAForm(t *testing.T) {
	a := newTestApp(t)
	type form struct {
		ID       uint
		Form     []struct{ Key, Type string }
		Settings map[string]any
	}
	rec := a.admin(http.MethodPost, pagesPath, map[string]any{"name": "Mine", "layout": "html",
		"html": `<setting id="large" type="switch" label="Large"></setting><p>Hi</p>`})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "large", decodeJSON[form](t, rec).Form[0].Key)
	rec = a.admin(http.MethodPost, pagesPath, map[string]any{"name": "Over", "layout": "photo_overlay", "settings": map[string]any{"backdrop": "Strong"},
		"items": []any{map[string]any{"zone": "photo", "widget": "core/photo"}}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	over := decodeJSON[form](t, rec).ID
	for _, page := range decodeJSON[[]form](t, a.admin(http.MethodGet, pagesPath, nil)) {
		if page.ID == over {
			assert.Equal(t, "choice", page.Form[0].Type)
			assert.Equal(t, map[string]any{"backdrop": "Strong"}, page.Settings)
		}
	}
	rec = a.admin(http.MethodPost, pagesPath+"/html", map[string]any{"layout": "photo_overlay", "settings": map[string]any{"backdrop": "Strong"},
		"items": []any{map[string]any{"zone": "photo", "widget": "core/photo"}}})
	assert.Contains(t, decodeJSON[map[string]string](t, rec)["html"], `default="Strong"`)
}
