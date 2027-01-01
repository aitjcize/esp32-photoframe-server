package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

func TestClassicPage(t *testing.T) {
	id := uint(3)
	d := model.Device{
		ShowDate: true, ShowPhotoDate: true, ShowWeather: true, ShowCalendar: true, DateFormat: "02.01.2006",
		WeatherLat: 25, WeatherLon: 121, CalendarID: "family", CalendarConnectionID: &id, MaxCalendarEvents: 99,
	}
	places := func(p widget.Page) map[string][]string {
		out := map[string][]string{}
		for _, item := range p.Items {
			out[item.Zone] = append(out[item.Zone], item.Widget.ID)
		}
		return out
	}
	for layout, want := range map[string]map[string][]string{
		"photo_info":    {"start": {"core/date", "core/photo-date"}, "end": {"core/weather"}, "body": {"core/calendar"}},
		"photo_overlay": {"start": {"core/date", "core/photo-date", "core/calendar"}, "end": {"core/weather"}},
		"side_panel":    {"start": {"core/date", "core/photo-date", "core/weather"}, "body": {"core/calendar"}},
	} {
		d.Layout = layout
		page := ClassicPage(&d)
		assert.Equal(t, layout, page.Layout)
		assert.Equal(t, want, places(page), layout)
	}
	page := ClassicPage(&d)
	assert.Equal(t, map[string]any{"format": "02.01.2006"}, page.Items[1].Settings)
	assert.Equal(t, map[string]any{"place": map[string]any{"lat": 25.0, "lon": 121.0}}, page.Items[2].Settings)
	assert.Equal(t, map[string]any{
		"calendar": map[string]any{"id": "family", "connection_id": &id}, "max": model.MaxCalendarEventsLimit,
	}, page.Items[3].Settings)

	// A frame from before there were layouts, and one that shows nothing
	assert.Equal(t, "photo_overlay", ClassicPage(&model.Device{ShowDate: true}).Layout)
	assert.Empty(t, ClassicPage(&model.Device{}).Items)
}

// Without a time zone for the frame, a photo's date is the day it was stored
// with, whatever the server's own zone is.
func TestPhotoTakenAsIs(t *testing.T) {
	assert.Nil(t, PhotoTaken{}.asIs().At)
	for _, zone := range []*time.Location{time.UTC, time.FixedZone("", 9*3600), time.FixedZone("", -10*3600)} {
		at := time.Date(2024, 3, 5, 23, 30, 0, 0, zone)
		got := PhotoTaken{At: &at}.asIs()
		assert.True(t, got.Local)
		assert.Equal(t, "2024-03-05 23:30", got.At.UTC().Format("2006-01-02 15:04"))
	}
	local := time.Date(2024, 3, 5, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, PhotoTaken{At: &local, Local: true}, PhotoTaken{At: &local, Local: true}.asIs())
}

// The weather says where it is, if the place was found by its name.
func TestWeatherKnowsItsPlace(t *testing.T) {
	w := &paintWeather{fetch: func(lat, lon float64) (*weather.CurrentWeather, error) {
		if lat == 0 {
			return nil, errNoPlace
		}
		return &weather.CurrentWeather{Temperature: 20}, nil
	}}
	at := func(place map[string]any) any {
		data, _ := w.source(context.Background(), map[string]any{"place": place}, time.Now())
		shown, _ := data.(map[string]any)
		return shown["place"]
	}
	assert.Equal(t, "Taipei", at(map[string]any{"lat": 25.0, "lon": 121.5, "name": "Taipei"}))
	assert.Nil(t, at(map[string]any{"lat": 25.0, "lon": 121.5}))
	assert.Nil(t, at(map[string]any{"lat": 0.0, "lon": 0.0, "name": "Nowhere"}))
}
