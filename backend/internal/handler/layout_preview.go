package handler

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/gcalendar"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

// LayoutPreview lays out a picture with settings not saved yet, with made up
// weather and events. See RendererService.PreviewHTML for where the photo
// goes.
// POST /api/layout-preview  body: the frame's size, orientation and layout
// settings, named as in /api/devices -> {html, width, height}
func (h *ImageHandler) LayoutPreview(c echo.Context) error {
	var req struct {
		Width             int    `json:"width"`
		Height            int    `json:"height"`
		Orientation       string `json:"orientation"`
		Layout            string `json:"layout"`
		DisplayMode       string `json:"display_mode"`
		ShowDate          bool   `json:"show_date"`
		ShowPhotoDate     bool   `json:"show_photo_date"`
		DateFormat        string `json:"date_format"`
		ShowWeather       bool   `json:"show_weather"`
		ShowCalendar      bool   `json:"show_calendar"`
		MaxCalendarEvents int    `json:"max_calendar_events"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if req.Width <= 0 || req.Width > maxDisplayDim || req.Height <= 0 || req.Height > maxDisplayDim {
		return respondError(c, http.StatusBadRequest, "display size out of range")
	}
	if err := validateMaxCalendarEvents(req.MaxCalendarEvents); err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}
	w, hgt := req.Width, req.Height
	if (req.Orientation == "portrait" && w > hgt) || (req.Orientation == "landscape" && w < hgt) {
		w, hgt = hgt, w
	}
	if !req.ShowDate && !req.ShowPhotoDate && !req.ShowWeather && !req.ShowCalendar {
		req.Layout = model.LayoutPhotoOverlay // With nothing to show, the photo is all there is
	}
	now := time.Now()
	taken := now.AddDate(-1, -2, -3)
	html, err := h.renderer.PreviewHTML(service.RenderOptions{
		Layout:         req.Layout,
		DisplayMode:    req.DisplayMode,
		Width:          w,
		Height:         hgt,
		NativeWidth:    req.Width,
		NativeHeight:   req.Height,
		ShowDate:       req.ShowDate,
		ShowPhotoDate:  req.ShowPhotoDate,
		PhotoDate:      &taken,
		PhotoDateLocal: true,
		ShowWeather:    req.ShowWeather,
		Weather:        &weather.CurrentWeather{Temperature: 21.5, WeatherCode: 2, Humidity: 48},
		ShowCalendar:   req.ShowCalendar,
		Events:         sampleEvents(now),
		MaxEvents:      req.MaxCalendarEvents,
		DateFormat:     req.DateFormat,
	})
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"html": html, "width": w, "height": hgt})
}

// sampleEvents fill a day, as many as a layout can be asked for. The app's
// preview has the same.
func sampleEvents(day time.Time) []gcalendar.Event {
	var events []gcalendar.Event
	for _, e := range []struct {
		hour, minute int
		what         string
	}{
		{10, 0, "Dentist"}, {12, 30, "Lunch with Ada"}, {15, 0, "Piano lesson"},
		{17, 30, "Football"}, {19, 0, "Dinner"}, {20, 30, "Film night"},
		{21, 0, "Call home"}, {21, 30, "Water the plants"}, {22, 0, "Read"}, {22, 30, "Bed"},
	} {
		start := time.Date(day.Year(), day.Month(), day.Day(), e.hour, e.minute, 0, 0, day.Location())
		// Not over yet, also late in the evening: an overlay starts at the next
		events = append(events, gcalendar.Event{Summary: e.what, Start: start, End: start.AddDate(0, 0, 1)})
	}
	return events
}
