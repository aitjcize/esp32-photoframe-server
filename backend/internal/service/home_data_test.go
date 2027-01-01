package service

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant/hatest"
)

var newYearsEve = time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC)

func TestStateText(t *testing.T) {
	for _, one := range []struct{ id, kind, state, unit, want, wantUnit string }{
		{"sensor.a", "temperature", "21.437", "°C", "21.4", "°C"},
		{"sensor.a", "temperature", "21", "°C", "21", "°C"},
		{"sensor.a", "temperature", "-0.04", "°C", "-0.04", "°C"},
		{"sensor.a", "temperature", "-0.004", "°C", "0.00", "°C"},
		{"sensor.a", "", "3.456", "kWh", "3.46", "kWh"},
		{"sensor.a", "", "1013.25", "hPa", "1013", "hPa"},
		{"sensor.a", "temperature", "unavailable", "°C", "–", ""},
		{"sensor.a", "", "unknown", "", "–", ""},
		{"sensor.a", "", "NaN", "", "NaN", ""},
		{"sensor.a", "", "bin day_1", "", "bin day_1", ""},
		{"sensor.a", "enum", "not_running", "", "Not running", ""},
		{"sensor.a", "timestamp", "2026-12-31T15:00:00+00:00", "", "15:00", ""},
		{"sensor.a", "timestamp", "2027-01-01T07:05:00+00:00", "", "Tomorrow, 07:05", ""},
		{"sensor.a", "date", "2027-01-04", "", "Mon, Jan 4", ""},
		{"binary_sensor.a", "door", "on", "", "Open", ""},
		{"binary_sensor.a", "door", "off", "", "Closed", ""},
		{"binary_sensor.a", "lock", "on", "", "Unlocked", ""},
		{"binary_sensor.a", "", "on", "", "On", ""},
		{"person.a", "", "not_home", "", "Away", ""},
		{"person.a", "", "Work", "", "Work", ""},
		{"person.a", "", "école", "", "École", ""},
		{"person.a", "", "家", "", "家", ""},
		{"lock.a", "", "locked", "", "Locked", ""},
		{"weather.a", "", "partlycloudy", "", "Partly cloudy", ""},
	} {
		text, unit := stateText(&homeassistant.State{EntityID: one.id, State: one.state,
			Attributes: map[string]any{"device_class": one.kind, "unit_of_measurement": one.unit}}, newYearsEve)
		assert.Equal(t, [2]string{one.want, one.wantUnit}, [2]string{text, unit}, "%s %s %s", one.id, one.kind, one.state)
	}
}

func homeSources(home *hatest.Home) func(from string, args map[string]any, now time.Time) (map[string]any, error) {
	sources := (&homeData{client: home.Client}).sources()
	return func(from string, args map[string]any, now time.Time) (map[string]any, error) {
		value, err := sources[from](context.Background(), args, now)
		if err != nil {
			return nil, err
		}
		// As a widget gets it
		out := map[string]any{}
		data, _ := json.Marshal(value)
		return out, json.Unmarshal(data, &out)
	}
}

func TestHomeStates(t *testing.T) {
	home := hatest.New(t, map[string]string{
		"/api/states/sensor.kitchen": `{"entity_id":"sensor.kitchen","state":"21.44","attributes":{"friendly_name":"Kitchen","device_class":"temperature","unit_of_measurement":"°C","access_token":"secret"}}`,
	})
	read := homeSources(home)
	one := map[string]any{"entity": "sensor.kitchen"}
	got, err := read(widget.FromState, one, newYearsEve)
	require.NoError(t, err)
	assert.Equal(t, "21.4", got["text"])
	assert.Equal(t, 21.44, got["number"])
	assert.Equal(t, "device_thermostat", got["icon"])
	assert.Equal(t, "", got["stale"])
	all, _ := json.Marshal(got)
	assert.NotContains(t, string(all), "secret", "attributes are not passed on")

	// One that was removed is shown as such, next to the others
	got, err = read(widget.FromStates, map[string]any{"entities": []any{"sensor.kitchen", "sensor.gone"}}, newYearsEve)
	require.NoError(t, err)
	items := got["items"].([]any)
	assert.Equal(t, "Kitchen", items[0].(map[string]any)["name"])
	assert.Equal(t, "–", items[1].(map[string]any)["text"])

	// The last value while there is no answer, with its time, for a day
	home.Down(true)
	got, err = read(widget.FromState, one, newYearsEve.Add(2*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, "21.4", got["text"])
	assert.Equal(t, "09:30", got["stale"])
	_, err = read(widget.FromStates, map[string]any{"entities": []any{"sensor.gone"}}, newYearsEve)
	assert.Error(t, err, "nothing to fall back to")
	_, err = read(widget.FromState, one, newYearsEve.Add(25*time.Hour))
	assert.Error(t, err)
	home.Down(false)
	got, err = read(widget.FromState, one, newYearsEve.Add(26*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, "", got["stale"])

	_, err = (&homeData{}).sources()[widget.FromState](context.Background(), one, newYearsEve)
	assert.ErrorIs(t, err, errNoHomeAssistant)
}

func TestHomeDataIsBounded(t *testing.T) {
	h := &homeData{}
	for i := range maxKept + 5 {
		h.keep(strconv.Itoa(i), keptData{at: newYearsEve.Add(time.Duration(i) * time.Second)})
	}
	assert.Len(t, h.last, maxKept)
	assert.NotContains(t, h.last, "4")
	assert.Contains(t, h.last, "5")
}

func TestHistoryPoints(t *testing.T) {
	from, to := newYearsEve.Add(-24*time.Hour), newYearsEve
	at := func(minutes int, state string) homeassistant.Point {
		return homeassistant.Point{State: state, At: from.Add(time.Duration(minutes) * time.Minute)}
	}
	points := historyPoints([]homeassistant.Point{at(-60, "20"), at(60, "unavailable"), at(120, "22"), at(121, "24")}, from, to)
	require.Len(t, points, 4)
	assert.Equal(t, 20.0, points[0][1])
	assert.GreaterOrEqual(t, points[0][0], from.UnixMilli())
	assert.Nil(t, points[1][1], "a gap")
	assert.Equal(t, 23.0, points[2][1], "averaged: closer than can be drawn")
	assert.Equal(t, [2]any{to.UnixMilli(), 24.0}, points[3], "until now")

	var busy []homeassistant.Point
	for i := range 24 * 60 {
		busy = append(busy, at(i, strconv.Itoa(i)))
	}
	assert.LessOrEqual(t, len(historyPoints(busy, from, to)), maxPoints+1)
	assert.Empty(t, historyPoints(nil, from, to))
}

func TestHomeLists(t *testing.T) {
	home := hatest.New(t, map[string]string{
		"/api/states/calendar.home": `{"entity_id":"calendar.home","state":"on","attributes":{"friendly_name":"Family"}}`,
		"/api/calendars/calendar.home": `[
			{"summary":"Later","start":{"dateTime":"2027-01-04T09:00:00Z"},"end":{"dateTime":"2027-01-04T10:00:00Z"}},
			{"summary":"Over","start":{"dateTime":"2026-12-31T08:00:00Z"},"end":{"dateTime":"2026-12-31T09:00:00Z"}},
			{"summary":"Dentist","start":{"dateTime":"2026-12-31T10:00:00Z"},"end":{"dateTime":"2026-12-31T11:00:00Z"}},
			{"summary":"Holiday","start":{"date":"2026-12-28"},"end":{"date":"2027-01-03"}},
			{"summary":"Night shift","start":{"dateTime":"2026-12-30T22:00:00Z"},"end":{"dateTime":"2026-12-31T10:00:00Z"}}]`,
		"/api/states/todo.shop":        `{"entity_id":"todo.shop","state":"2","attributes":{"friendly_name":"Shop"}}`,
		"/api/services/todo/get_items": `{"service_response":{"todo.shop":{"items":[{"summary":"Milk"},{"summary":"Card","due":"2027-01-01"}]}}}`,
	})
	read := homeSources(home)
	got, err := read(widget.FromEvents, map[string]any{"entity": "calendar.home", "days": 7}, newYearsEve)
	require.NoError(t, err)
	assert.Equal(t, "Family", got["name"])
	var seen []string
	for _, e := range got["events"].([]any) {
		e := e.(map[string]any)
		seen = append(seen, e["day"].(string)+"/"+e["time"].(string)+"/"+e["title"].(string))
	}
	assert.Equal(t, []string{"Today/All day/Holiday", "Today/Until 10:00/Night shift", "Today/10:00/Dentist", "Mon, Jan 4/09:00/Later"}, seen)

	got, err = read(widget.FromTodo, map[string]any{"entity": "todo.shop"}, newYearsEve)
	require.NoError(t, err)
	assert.Equal(t, []any{map[string]any{"title": "Milk", "due": ""}, map[string]any{"title": "Card", "due": "Tomorrow"}}, got["items"])

	// Without an answer on the next day, what was tomorrow is today
	home.Down(true)
	next := newYearsEve.Add(23 * time.Hour)
	got, err = read(widget.FromTodo, map[string]any{"entity": "todo.shop"}, next)
	require.NoError(t, err)
	assert.Equal(t, "Today", got["items"].([]any)[1].(map[string]any)["due"])
	assert.Equal(t, "Thu, Dec 31, 09:30", got["stale"])
	got, err = read(widget.FromEvents, map[string]any{"entity": "calendar.home", "days": 7}, next)
	require.NoError(t, err)
	assert.Len(t, got["events"], 2, "and what is over is gone")
}

func TestHomeCamera(t *testing.T) {
	var wide bytes.Buffer
	require.NoError(t, jpeg.Encode(&wide, image.NewRGBA(image.Rect(0, 0, 3200, 1800)), nil))
	home := hatest.New(t, map[string]string{"/api/camera_proxy/camera.door": wide.String(), "/api/camera_proxy/camera.odd": "no picture"})
	read := homeSources(home)
	got, err := read(widget.FromCamera, map[string]any{"entity": "camera.door"}, newYearsEve)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(got["image"].(string), "data:image/jpeg;base64,"))
	_, err = read(widget.FromCamera, map[string]any{"entity": "camera.odd"}, newYearsEve)
	assert.Error(t, err)
	// Never an old picture: it would pass for what is there now
	home.Down(true)
	_, err = read(widget.FromCamera, map[string]any{"entity": "camera.door"}, newYearsEve)
	assert.Error(t, err)
}

func TestTimesAreHomeAssistantsWithoutAPlace(t *testing.T) {
	home := hatest.New(t, map[string]string{"/api/config": `{"time_zone":"Asia/Taipei"}`})
	p := NewPagePainter(nil, nil, nil, home.Client)
	page := widget.Page{Layout: widget.LayoutDashboard, Items: []widget.Item{
		{Zone: widget.ZoneStart, Widget: widget.Find(widget.Date)},
		{Zone: widget.ZoneCards, Widget: widget.Find(widget.HAValue)},
	}}
	assert.Equal(t, "Asia/Taipei", p.scene(context.Background(), page, PagePicture{}).Now.Location().String())
	asked := len(home.Asked())
	p.scene(context.Background(), page, PagePicture{})
	assert.Len(t, home.Asked(), asked, "asked for once")

	elsewhere := hatest.New(t, map[string]string{"/api/config": `{"time_zone":"Europe/Paris"}`})
	p.home.client = elsewhere.Client
	assert.Equal(t, "Europe/Paris", p.scene(context.Background(), page, PagePicture{}).Now.Location().String(), "another Home Assistant")
	p.home.client = home.Client

	page.Items = page.Items[:1]
	assert.Equal(t, time.Local, p.scene(context.Background(), page, PagePicture{}).Now.Location(), "it shows nothing from there")
}
