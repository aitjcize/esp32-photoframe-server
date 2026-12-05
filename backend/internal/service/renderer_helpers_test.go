package service

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/gcalendar"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

func TestCalcDPMM(t *testing.T) {
	cases := []struct {
		name           string
		lw, lh, nw, nh int
		wantDPI        float64
	}{
		{"7.3in 800x480", 800, 480, 800, 480, 800 / (160.0 / 25.4)},
		{"same panel, portrait", 480, 800, 480, 800, 480 / (96.0 / 25.4)},
		{"13.3in 1600x1200", 1600, 1200, 1600, 1200, 1600 / (270.4 / 25.4)},
		{"unknown panel defaults to 150 DPI", 640, 400, 640, 400, 150},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.InDelta(t, tc.wantDPI/25.4, calcDPMM(tc.lw, tc.lh, tc.nw, tc.nh), 1e-9)
		})
	}
}

func TestCalcMaxEventsAndPhotoRatio(t *testing.T) {
	cases := []struct {
		layout     string
		w, h       int
		wantEvents int
		wantRatio  float64
	}{
		{model.LayoutPhotoInfo, 800, 480, 2, 0.75},
		{model.LayoutPhotoInfo, 1600, 1200, 8, 0.75},
		{model.LayoutPhotoInfo, 480, 800, 2, 0.65},
		{model.LayoutPhotoInfo, 1200, 1600, 8, 0.60},
		{model.LayoutPhotoOverlay, 800, 480, 1, 1.0},
		{model.LayoutPhotoOverlay, 1600, 1200, 3, 1.0},
		{model.LayoutSidePanel, 800, 480, 2, 0.80},
		{model.LayoutSidePanel, 1600, 1200, 6, 0.80},
		{model.LayoutSidePanel, 1200, 1600, 6, 0.60},
		{"", 1600, 1200, 1, 1.0},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.wantEvents, calcMaxEvents(tc.layout, tc.w, tc.h), "%s %dx%d events", tc.layout, tc.w, tc.h)
		assert.Equal(t, tc.wantRatio, calcPhotoRatio(tc.layout, tc.w, tc.h), "%s %dx%d ratio", tc.layout, tc.w, tc.h)
	}
}

func TestResolveMaxEvents(t *testing.T) {
	// 0 keeps the layout's default; a set count wins in every layout.
	assert.Equal(t, 1, resolveMaxEvents(0, model.LayoutPhotoOverlay, 800, 480))
	assert.Equal(t, 3, resolveMaxEvents(0, model.LayoutPhotoOverlay, 1600, 1200))
	for _, layout := range []string{model.LayoutPhotoOverlay, model.LayoutPhotoInfo, model.LayoutSidePanel} {
		assert.Equal(t, 6, resolveMaxEvents(6, layout, 800, 480), layout)
		assert.Equal(t, 1, resolveMaxEvents(1, layout, 1600, 1200), layout)
	}
	assert.Equal(t, model.MaxCalendarEventsLimit, resolveMaxEvents(99, model.LayoutPhotoOverlay, 800, 480))
}

func TestFilterEventsForLayout(t *testing.T) {
	allDay := gcalendar.Event{Summary: "holiday", AllDay: true}
	standup := gcalendar.Event{Summary: "standup"}
	lunch := gcalendar.Event{Summary: "lunch"}
	names := func(evs []gcalendar.Event) []string {
		out := []string{}
		for _, e := range evs {
			out = append(out, e.Summary)
		}
		return out
	}
	cases := []struct {
		name   string
		events []gcalendar.Event
		max    int
		want   []string
	}{
		{"room for all", []gcalendar.Event{allDay, standup}, 3, []string{"holiday", "standup"}},
		{"cut to max", []gcalendar.Event{allDay, standup, lunch}, 2, []string{"holiday", "standup"}},
		{"one slot prefers a timed event", []gcalendar.Event{allDay, standup, lunch}, 1, []string{"standup"}},
		{"one slot, only all-day events", []gcalendar.Event{allDay}, 1, []string{"holiday"}},
		{"nothing to show", nil, 1, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, names(filterEventsForLayout(model.LayoutPhotoOverlay, tc.events, tc.max)))
		})
	}
}

func TestImageToBase64EncodesAJPEG(t *testing.T) {
	s, err := imageToBase64(image.NewRGBA(image.Rect(0, 0, 7, 5)))
	require.NoError(t, err)
	data, err := base64.StdEncoding.DecodeString(s)
	require.NoError(t, err)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Equal(t, 7, cfg.Width)
	assert.Equal(t, 5, cfg.Height)
}

func solid(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

// Render needs a local Chrome/Chromium; it is skipped without one.
func TestRenderComposesThePhotoAtThePanelSize(t *testing.T) {
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("no Chrome/Chromium for the renderer")
	}
	s, err := NewRendererService()
	require.NoError(t, err)
	defer s.Close()

	taken := time.Date(2019, 7, 4, 12, 0, 0, 0, time.UTC)
	now := time.Now()
	cases := []struct {
		name string
		opts RenderOptions
	}{
		{"overlay with date and weather", RenderOptions{
			Layout: model.LayoutPhotoOverlay, Width: 160, Height: 96, NativeWidth: 160, NativeHeight: 96,
			ShowDate: true, ShowWeather: true, Weather: &weather.CurrentWeather{Temperature: 21, WeatherCode: 3},
			Timezone: "Asia/Taipei", DateFormat: "2006-01-02",
		}},
		{"info strip with photo date and calendar", RenderOptions{
			Layout: model.LayoutPhotoInfo, DisplayMode: "fit", Width: 96, Height: 160, NativeWidth: 160, NativeHeight: 96,
			ShowPhotoDate: true, PhotoDate: &taken, Timezone: "UTC", ShowCalendar: true,
			Events: []gcalendar.Event{{Summary: "Standup", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}},
		}},
		{"side panel", RenderOptions{
			Layout: model.LayoutSidePanel, Width: 200, Height: 120, NativeWidth: 200, NativeHeight: 120,
			ShowCalendar: true, Events: []gcalendar.Event{{Summary: "Trip", AllDay: true}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.opts.Photo = solid(64, 48, color.RGBA{200, 30, 30, 255})
			img, err := s.Render(tc.opts)
			require.NoError(t, err)
			assert.Equal(t, image.Rect(0, 0, tc.opts.Width, tc.opts.Height), img.Bounds())
		})
	}

	// A plain cover render of a solid photo is that color edge to edge.
	img, err := s.Render(RenderOptions{Layout: model.LayoutPhotoOverlay, Width: 80, Height: 48, NativeWidth: 80, NativeHeight: 48,
		Photo: solid(40, 24, color.RGBA{0, 0, 255, 255})})
	require.NoError(t, err)
	r, g, b, _ := img.At(40, 24).RGBA()
	assert.Less(t, math.Abs(float64(r>>8)-0), 30.0)
	assert.Less(t, math.Abs(float64(g>>8)-0), 30.0)
	assert.Greater(t, b>>8, uint32(200))
}
