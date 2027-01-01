package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

const (
	morning = "aaaaaaaa"
	evening = "bbbbbbbb"
)

func (a *testApp) agent() string {
	a.t.Helper()
	rec := a.admin(http.MethodPost, "/api/auth/tokens", map[string]any{"name": "Agent", "scope": "agent"})
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeJSON[map[string]string](a.t, rec)["token"]
}

// hall is a frame with a schedule from this server and one from its storage.
func (a *testApp) hall(d model.Device) model.Device {
	a.t.Helper()
	d.Name, d.Host = "Hall", "192.0.2.7"
	d, token := a.device(d)
	config := fmt.Sprintf(`{"rotate_schedules":[
		{"id":%q,"cron":["0 7 * * *"],"source":"url","url":"http://server:9607/image","access_token":%q},
		{"id":%q,"cron":["0 19 * * *"],"source":"storage","url":""}]}`, morning, token, evening)
	require.NoError(a.t, a.db.Model(&d).Update("device_config", config).Error)
	return d
}

type framesAnswer []struct {
	Rotates   *bool
	Schedules []struct {
		ID     string
		Cron   []string
		Here   bool
		Source string
		PageID *uint `json:"page_id"`
		Photos map[string]any
		Spots  map[string]model.Spot
	}
}

func (a *testApp) framesFor(key string) framesAnswer {
	a.t.Helper()
	rec := a.request(http.MethodGet, pagesPath+"/frames", nil, key)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decodeJSON[framesAnswer](a.t, rec)
}

// A calendar is found by its name, and only one there is can be shown.
func TestAgentPutsACalendarOnAFrame(t *testing.T) {
	a := newTestApp(t)
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/calendar/v3/users/me/calendarList" {
			fmt.Fprint(w, `{"items":[{"id":"family-id","summary":"Family"}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(google.Close)
	blockExternalHTTP(t, map[string]*httptest.Server{"www.googleapis.com": google})
	signedIn, err := json.Marshal(model.GoogleState{AccessToken: "at", RefreshToken: "rt", Expiry: time.Now().Add(time.Hour)})
	require.NoError(t, err)
	account := model.Connection{Source: model.SourceGoogleCalendar, Name: "Mine", Enabled: true, State: string(signedIn)}
	require.NoError(t, a.db.Create(&account).Error)
	d := a.hall(model.Device{Source: model.SourceGallery})
	key := a.agent()

	rec := a.request(http.MethodGet, pagesPath+"/choices", nil, key)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"Family"`)
	assert.NotContains(t, rec.Body.String(), `"rt"`)
	page := a.page(map[string]any{"name": "Day", "layout": "html", "html": `<widget id="events" type="core/calendar"></widget>`})
	show := func(id string) (int, string) {
		rec := a.request(http.MethodPut, fmt.Sprintf("%s/%d/frames/%d", pagesPath, page.ID, d.ID), map[string]any{
			"schedule": morning,
			"spots": map[string]any{"events": map[string]any{"settings": map[string]any{
				"calendar": map[string]any{"id": id, "connection_id": account.ID}}}},
		}, key)
		return rec.Code, rec.Body.String()
	}
	code, said := show("another-id")
	assert.Equal(t, http.StatusBadRequest, code, said)
	assert.Contains(t, said, "no such calendar")
	code, said = show("family-id")
	require.Equal(t, http.StatusOK, code, said)
	assert.Equal(t, "family-id", a.framesFor(key)[0].Schedules[0].Spots["events"].Settings["calendar"].(map[string]any)["id"])
}

func TestAgentPutsAPageOnAFrame(t *testing.T) {
	a := newTestApp(t)
	a.home(map[string]string{"/api/states": `[{"entity_id":"sensor.living","state":"21.7","attributes":{"friendly_name":"Living Room"}}]`})
	require.NoError(t, a.db.Create(&model.Album{Source: model.SourceGallery, Name: "Kids"}).Error)
	d := a.hall(model.Device{Source: model.SourceGallery, RotationOrder: model.RotationNewestFirst, WeatherLat: 25.03, WeatherLon: 121.56})
	key := a.agent()
	page := a.page(map[string]any{"name": "Living", "layout": "html", "html": `<setting id="large" type="switch" label="Large"></setting><widget id="photo" type="core/photo"></widget>
<widget id="chart" type="core/ha-chart"></widget><widget id="sky" type="core/weather"></widget>
<placeholder id="more" label="More"></placeholder>`})
	show := func(schedule string, spots map[string]any) (int, string) {
		rec := a.request(http.MethodPut, fmt.Sprintf("%s/%d/frames/%d", pagesPath, page.ID, d.ID),
			map[string]any{"schedule": schedule, "spots": spots}, key)
		return rec.Code, rec.Body.String()
	}
	chart := func(entity string) map[string]any {
		return map[string]any{"chart": map[string]any{"settings": map[string]any{"entity": entity}}}
	}

	before := a.framesFor(key)[0]
	require.Len(t, before.Schedules, 2)
	assert.True(t, *before.Rotates)
	assert.True(t, before.Schedules[0].Here)
	assert.Equal(t, []string{"0 7 * * *"}, before.Schedules[0].Cron)
	assert.Equal(t, "gallery", before.Schedules[0].Photos["source"])
	assert.False(t, before.Schedules[1].Here)

	for _, c := range []struct {
		schedule string
		spots    map[string]any
		code     int
		why      string
	}{
		{evening, chart("sensor.living"), http.StatusConflict, "from this server"},
		{"cccccccc", chart("sensor.living"), http.StatusNotFound, "no such schedule"},
		{morning, nil, http.StatusBadRequest, "Still to choose: entity for chart (core/ha-chart)"},
		{morning, chart("sensor.attic"), http.StatusBadRequest, "no sensor.attic in Home Assistant"},
		{morning, map[string]any{"*": map[string]any{"settings": map[string]any{"small": true}}}, http.StatusBadRequest, "no setting \\\"small\\\" of its own"},
		{morning, map[string]any{"map": map[string]any{}}, http.StatusBadRequest, "no \\\"map\\\" on the page"},
		{morning, map[string]any{"photo": map[string]any{"settings": map[string]any{"photos": map[string]any{"source": "ai_generation", "ai_prompt": "A cat"}}}},
			http.StatusBadRequest, "can only be chosen in"},
		{morning, map[string]any{"photo": map[string]any{"settings": map[string]any{"photos": map[string]any{"source": "url_proxy", "image_urls": []string{"http://192.168.0.1/"}}}}},
			http.StatusBadRequest, "can only be chosen in"},
		{morning, map[string]any{"more": map[string]any{"widget": "core/calendar", "settings": map[string]any{"calendar": map[string]any{"id": "x", "connection_id": 9}}}},
			http.StatusBadRequest, "no such calendar account"},
	} {
		code, said := show(c.schedule, c.spots)
		assert.Equal(t, c.code, code, said)
		assert.Contains(t, said, c.why)
	}
	assert.Equal(t, before, a.framesFor(key)[0], "nothing changed")

	with := chart("sensor.living")
	with["*"] = map[string]any{"settings": map[string]any{"large": true}}
	code, said := show(morning, with)
	require.Equal(t, http.StatusOK, code, said)
	assert.NotContains(t, said, "25.03", "where the user lives")
	got := a.framesFor(key)[0].Schedules[0]
	assert.Equal(t, page.ID, *got.PageID)
	assert.Equal(t, map[string]any{"large": true}, got.Spots["*"].Settings)
	assert.Equal(t, "sensor.living", got.Spots["chart"].Settings["entity"])
	photos := got.Spots["photo"].Settings["photos"].(map[string]any)
	assert.Equal(t, "gallery", photos["source"], "those it showed before")
	assert.Equal(t, model.RotationNewestFirst, photos["rotation_order"])
	assert.NotContains(t, got.Spots["sky"].Settings, "place")
	shown := d
	require.True(t, service.ApplyScheduleBinding(a.db, &shown, morning))
	onFrame, err := service.PageToShow(a.db, &shown)
	require.NoError(t, err)
	for _, item := range onFrame.Items {
		if item.ID == "sky" {
			assert.Equal(t, 25.03, item.Settings["place"].(map[string]any)["lat"], "as it had for its photos")
		}
	}
	assert.Equal(t, model.SourceGallery, a.reload(d).Source, "only the schedule")

	// What isn't given stays
	code, said = show(morning, map[string]any{
		"photo": map[string]any{"settings": map[string]any{"photos": map[string]any{"source": "gallery", "album_ids": []int{1}}}},
		"more":  map[string]any{"widget": "core/date"},
	})
	require.Equal(t, http.StatusOK, code, said)
	got = a.framesFor(key)[0].Schedules[0]
	assert.Equal(t, "sensor.living", got.Spots["chart"].Settings["entity"])
	assert.Equal(t, "core/date", got.Spots["more"].Widget)
	assert.Equal(t, []any{1.0}, got.Spots["photo"].Settings["photos"].(map[string]any)["album_ids"])

	// The next page has the same photos and place
	page = a.page(map[string]any{"name": "Next", "layout": "html",
		"html": `<widget id="p" type="core/photo"></widget><widget id="w" type="core/weather"></widget>`})
	require.NoError(t, a.db.Model(&d).Updates(map[string]any{"weather_lat": 0, "weather_lon": 0}).Error)
	code, said = show(morning, nil)
	require.Equal(t, http.StatusOK, code, said)
	assert.Equal(t, []any{1.0}, a.framesFor(key)[0].Schedules[0].Spots["p"].Settings["photos"].(map[string]any)["album_ids"])
}

// What is in a placeholder counts, also where only its settings are given.
func TestAgentChangesWhatIsInAPlaceholder(t *testing.T) {
	a := newTestApp(t)
	a.home(map[string]string{"/api/states": `[{"entity_id":"sensor.a"},{"entity_id":"sensor.b"}]`})
	d := a.hall(model.Device{Source: model.SourceGallery})
	key := a.agent()
	page := a.page(map[string]any{"name": "Day", "layout": "html",
		"html": `<placeholder id="x" label="X"></placeholder><placeholder id="y" type="core/ha-value" label="Y"></placeholder>`})
	show := func(id, kind string, settings map[string]any) (int, string) {
		rec := a.request(http.MethodPut, fmt.Sprintf("%s/%d/frames/%d", pagesPath, page.ID, d.ID),
			map[string]any{"schedule": morning, "spots": map[string]any{id: map[string]any{"widget": kind, "settings": settings}}}, key)
		return rec.Code, rec.Body.String()
	}
	entity := func(name string) map[string]any { return map[string]any{"entity": name} }
	code, said := show("y", "", entity("sensor.a"))
	require.Equal(t, http.StatusOK, code, said)
	code, said = show("x", "core/ha-value", entity("sensor.a"))
	require.Equal(t, http.StatusOK, code, said)
	code, said = show("x", "", entity("sensor.gone"))
	assert.Equal(t, http.StatusBadRequest, code, said)
	code, said = show("x", "", entity("sensor.b"))
	assert.Equal(t, http.StatusOK, code, said)
	// The page's own, by its name
	code, said = show("y", "core/ha-value", nil)
	assert.Equal(t, http.StatusOK, code, said)
	assert.Equal(t, "sensor.a", a.framesFor(key)[0].Schedules[0].Spots["y"].Settings["entity"])
	// Not a setting that waits for the page to have photos there
	code, said = show("x", "core/date", map[string]any{"photos": map[string]any{"source": "ai_generation", "ai_prompt": "A cat"}})
	assert.Equal(t, http.StatusBadRequest, code, said)
	assert.Contains(t, said, "no setting")
}

// AI pictures cost money with each one, so a page doesn't take them over.
func TestAgentDoesNotSpreadAIPictures(t *testing.T) {
	a := newTestApp(t)
	d := a.hall(model.Device{Source: model.SourceAIGeneration, AIPrompt: "My secret garden"})
	key := a.agent()
	assert.NotContains(t, a.request(http.MethodGet, pagesPath+"/frames", nil, key).Body.String(), "secret")
	page := a.page(map[string]any{"name": "Photo", "layout": "html", "html": `<widget id="p" type="core/photo"></widget>`})
	rec := a.request(http.MethodPut, fmt.Sprintf("%s/%d/frames/%d", pagesPath, page.ID, d.ID), map[string]any{"schedule": morning}, key)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "Still to choose: photos for p (core/photo)")
}

// Firmware from before rotate_schedules has one schedule, the frame's own.
func TestAgentPutsAPageOnAnOldFrame(t *testing.T) {
	a := newTestApp(t)
	d, token := a.device(model.Device{Name: "Old"})
	require.NoError(t, a.db.Model(&d).Update("device_config",
		fmt.Sprintf(`{"auto_rotate":false,"rotate_cron":["0 * * * *"],"rotation_mode":"url","image_url":"http://server/image","access_token":%q}`, token)).Error)
	key := a.agent()
	frame := a.framesFor(key)[0]
	assert.False(t, *frame.Rotates)
	require.Len(t, frame.Schedules, 1)
	assert.True(t, frame.Schedules[0].Here)
	page := a.page(map[string]any{"name": "Day", "layout": "html", "html": `<widget id="d" type="core/date"></widget>`})
	rec := a.request(http.MethodPut, fmt.Sprintf("%s/%d/frames/%d", pagesPath, page.ID, d.ID), map[string]any{"schedule": ""}, key)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), fmt.Sprintf(`"page_id":%d`, page.ID), "what it shows now")
	assert.Equal(t, page.ID, *a.reload(d).PageID)
	assert.Equal(t, model.SourcePage, a.reload(d).Source)
}

// A schedule set up here counts, also if its token is of no frame.
func TestScheduleSetUpHereIsFromHere(t *testing.T) {
	a := newTestApp(t)
	d, _ := a.device(model.Device{})
	require.NoError(t, a.db.Model(&d).Update("device_config",
		`{"rotate_schedules":[{"id":"aaaaaaaa","cron":[],"source":"url","url":"http://server/image","access_token":"other"}]}`).Error)
	key := a.agent()
	assert.False(t, a.framesFor(key)[0].Schedules[0].Here)
	// A token made by hand lets the frame in, a key of an agent doesn't
	with := func(token string) bool {
		require.NoError(t, a.db.Model(&d).Update("device_config",
			fmt.Sprintf(`{"rotate_schedules":[{"id":"bbbbbbbb","source":"url","url":"http://server/image","access_token":%q}]}`, token)).Error)
		return a.framesFor(key)[0].Schedules[0].Here
	}
	rec := a.admin(http.MethodPost, "/api/auth/tokens", map[string]any{"name": "By hand"})
	assert.True(t, with(decodeJSON[map[string]string](t, rec)["token"]))
	assert.False(t, with(key))
	require.NoError(t, a.db.Model(&d).Update("device_config",
		`{"rotate_schedules":[{"id":"aaaaaaaa","cron":[],"source":"url","url":"http://server/image","access_token":"other"}]}`).Error)
	_, err := service.SetScheduleBinding(a.db, d.ID, morning, model.SourceGallery, nil, "", nil, nil, nil, service.PageChoice{})
	require.NoError(t, err)
	assert.True(t, a.framesFor(key)[0].Schedules[0].Here)
}

func TestChoicesForAgents(t *testing.T) {
	a := newTestApp(t)
	immich := model.Connection{Source: model.SourceImmich, Name: "Home", Enabled: true}
	require.NoError(t, a.db.Create(&immich).Error)
	require.NoError(t, a.db.Create(&model.Connection{Source: model.SourceGoogleCalendar, Name: "Family", Enabled: true}).Error)
	off := model.Connection{Source: model.SourceGoogleCalendar, Name: "Off"}
	require.NoError(t, a.db.Create(&off).Error)
	require.NoError(t, a.db.Model(&off).Update("enabled", false).Error)
	kids := model.Album{Source: model.SourceImmich, ConnectionID: &immich.ID, Name: "Kids"}
	require.NoError(t, a.db.Create(&kids).Error)
	require.NoError(t, a.db.Create(&model.Album{Source: model.SourceImmich, ConnectionID: &immich.ID, ExternalID: "b", Name: "Empty"}).Error)
	photo := model.Image{Source: model.SourceImmich, ConnectionID: &immich.ID}
	require.NoError(t, a.db.Create(&photo).Error)
	require.NoError(t, a.db.Create(&model.ImageAlbumMembership{ImageID: photo.ID, AlbumID: kids.ID}).Error)
	rec := a.request(http.MethodGet, pagesPath+"/choices", nil, a.agent())
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, fmt.Sprintf(`{"photos":[{"source":"gallery","name":"Gallery","albums":[]},
		{"source":"immich","connection_id":%d,"name":"Home","albums":[{"id":%d,"name":"Kids","photos":1}]}],
		"calendars":[],"problems":["the calendars of Family can't be read: sign in to it again in the server"]}`, immich.ID, kids.ID), rec.Body.String())
}
