package handler

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant/hatest"
)

func pagesPath(d model.Device) string { return fmt.Sprintf("/api/devices/%d/pages", d.ID) }

func dashboard(items ...map[string]any) map[string]any {
	if items == nil {
		items = []map[string]any{}
	}
	return map[string]any{"name": "Morning", "layout": "dashboard", "items": items}
}

func (a *testApp) page(d model.Device, body map[string]any) model.FramePage {
	a.t.Helper()
	rec := a.admin(http.MethodPost, pagesPath(d), body)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeJSON[model.FramePage](a.t, rec)
}

// home connects the server to a Home Assistant.
func (a *testApp) home(answers map[string]string) *hatest.Home {
	home := hatest.New(a.t, answers)
	require.NoError(a.t, a.settings.Set("home_assistant_url", home.Server.URL))
	require.NoError(a.t, a.settings.Set("home_assistant_token", hatest.Token))
	return home
}

func TestPagesAPI(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{Name: "Hall", Source: model.SourceGallery})
	other, _ := a.device(model.Device{Name: "Study"})
	value := map[string]any{"zone": "cards", "widget": "core/ha-value", "size": "wide", "settings": map[string]any{"entity": "sensor.a"}}
	page := a.page(d, dashboard(value))
	one := fmt.Sprintf("%s/%d", pagesPath(d), page.ID)

	rec := a.admin(http.MethodPut, one, map[string]any{"name": "Evening", "layout": "dashboard", "items": []any{value, value}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	pages := decodeJSON[[]model.FramePage](t, a.admin(http.MethodGet, pagesPath(d), nil))
	require.Len(t, pages, 1)
	assert.Equal(t, "Evening", pages[0].Name)
	assert.Equal(t, "sensor.a", pages[0].Items[1].Settings["entity"])
	assert.Equal(t, "[]\n", a.admin(http.MethodGet, pagesPath(other), nil).Body.String())

	// Clients read settings without looking whether there are any
	bare := a.admin(http.MethodPost, pagesPath(other), dashboard(map[string]any{"zone": "start", "widget": "core/date"}))
	assert.Contains(t, bare.Body.String(), `"settings":{}`)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodPost, pagesPath(d), map[string]any{"name": "x", "layout": "grid"}).Code)
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodPut, fmt.Sprintf("%s/%d", pagesPath(other), page.ID), dashboard()).Code)
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, "/api/devices/999/pages", nil).Code)
	assert.Equal(t, http.StatusUnauthorized, a.request(http.MethodGet, pagesPath(d), nil, "").Code)

	// The frame's page; a client that doesn't know of pages leaves it
	device := fmt.Sprintf("/api/devices/%d", d.ID)
	put := func(path string, body map[string]any) int { return a.admin(http.MethodPut, path, body).Code }
	assert.Equal(t, http.StatusOK, put(device, map[string]any{"name": "Hall", "page_id": page.ID}))
	assert.Equal(t, http.StatusOK, put(device, map[string]any{"name": "Hall"}))
	assert.Equal(t, page.ID, *a.reload(d).PageID)
	assert.Equal(t, http.StatusNotFound, put(device, map[string]any{"name": "Renamed", "page_id": 999}))
	assert.Equal(t, "Hall", a.reload(d).Name, "nothing changed")
	assert.Equal(t, http.StatusOK, put(device, map[string]any{"name": "Hall", "page_id": 0}))
	assert.Nil(t, a.reload(d).PageID)

	// And that of a schedule
	schedule := schedulePath(d, morningID)
	assert.Equal(t, http.StatusOK, put(schedule, map[string]any{"source": "", "page_id": page.ID}))
	assert.Equal(t, page.ID, *a.bindings(d)[0].PageID)
	assert.Equal(t, http.StatusOK, put(schedule, map[string]any{"source": model.SourceFractal}))
	assert.Equal(t, http.StatusOK, put(schedule, map[string]any{"source": ""}))
	assert.Equal(t, page.ID, *a.bindings(d)[0].PageID)
	assert.Equal(t, http.StatusNotFound, put(schedule, map[string]any{"source": model.SourceFractal, "page_id": 999}))
	assert.Empty(t, a.bindings(d)[0].Source, "nothing changed")
	assert.Equal(t, http.StatusOK, put(schedule, map[string]any{"source": "", "page_id": nil}))
	assert.Empty(t, a.bindings(d))

	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodDelete, fmt.Sprintf("%s/%d", pagesPath(other), page.ID), nil).Code)
	assert.Equal(t, http.StatusOK, a.admin(http.MethodDelete, one, nil).Code)
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodDelete, one, nil).Code)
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
	assert.Equal(t, "core/date", got.Widgets[0].ID)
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
	ask := func(items ...map[string]any) string {
		rec := a.admin(http.MethodPost, "/api/layout-preview", map[string]any{
			"width": 800, "height": 480, "display_type": "bwry", "page": dashboard(items...)})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeJSON[struct{ HTML string }](t, rec).HTML
	}
	html := ask(map[string]any{"zone": "cards", "widget": "core/ha-value", "settings": map[string]any{"entity": "sensor.a"}},
		map[string]any{"zone": "cards", "widget": "core/ha-todo"})
	assert.Contains(t, html, "17.3", "what it shows now")
	assert.Contains(t, html, "Milk", "an example until it has a list")
	assert.NotContains(t, html, "<script")
	ask()
	rec := a.admin(http.MethodPost, "/api/layout-preview", map[string]any{"width": 800, "height": 480,
		"page": dashboard(map[string]any{"zone": "cards", "widget": "ada/none"})})
	assert.Equal(t, http.StatusBadRequest, rec.Code)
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
	page := a.page(d, dashboard(map[string]any{"zone": "cards", "widget": "core/ha-value", "settings": map[string]any{"entity": "sensor.a"}}))
	require.Equal(t, http.StatusOK, a.admin(http.MethodPut, schedulePath(d, morningID), map[string]any{"source": "", "page_id": page.ID}).Code)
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
