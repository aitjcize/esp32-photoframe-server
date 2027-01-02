package handler

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"net/http"
	"slices"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/faces"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/gcalendar"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

// LayoutPreview lays out a picture with settings not saved yet, with made up
// weather and events. See widget.Painter.PreviewHTML for where the photo
// goes.
// POST /api/layout-preview  body: the frame's size, orientation and layout
// settings, named as in /api/devices -> {html, width, height}. A page comes as
// a picture, with where its items are and what they say: {image (JPEG in
// base64), width, height, boxes: [{item, x, y, width, height, text}], old}.
// With page.html they are of the items it answers with, as they are in it, and
// unseen has the IDs of those that take no space.
// With image_id that photo is shown as the item it names, as a push of it would.
// old: drawn a while ago, ask again with fresh: true for how it is now.
func (h *ImageHandler) LayoutPreview(c echo.Context) error {
	var req struct {
		Width             int    `json:"width"`
		Height            int    `json:"height"`
		Orientation       string `json:"orientation"`
		Layout            string `json:"layout"`
		DisplayMode       string `json:"display_mode"`
		BackgroundColor   string `json:"background_color"`
		ShowDate          bool   `json:"show_date"`
		ShowPhotoDate     bool   `json:"show_photo_date"`
		DateFormat        string `json:"date_format"`
		ShowWeather       bool   `json:"show_weather"`
		ShowCalendar      bool   `json:"show_calendar"`
		MaxCalendarEvents int    `json:"max_calendar_events"`
		// Base64, for cover to keep its faces in view
		Photo []byte `json:"photo"`
		// A page of widgets in place of the settings, with the data there is now
		Page *struct {
			Layout string           `json:"layout"`
			Items  []model.PageItem `json:"items"`
			HTML   string           `json:"html"`
			// For the page's own settings
			Settings map[string]any `json:"settings"`
		} `json:"page"`
		ImageID     uint   `json:"image_id"`
		Item        string `json:"item"`
		DisplayType string `json:"display_type"`
		Fresh       bool   `json:"fresh"`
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
	device := &model.Device{
		Layout: req.Layout, DateFormat: req.DateFormat, MaxCalendarEvents: req.MaxCalendarEvents,
		ShowDate: req.ShowDate, ShowPhotoDate: req.ShowPhotoDate,
		ShowWeather: req.ShowWeather, ShowCalendar: req.ShowCalendar,
	}
	colors := service.ColorModelFor(&model.Device{DisplayType: req.DisplayType})
	if req.Page != nil {
		// An agent's key doesn't show what there is at home, nor
		// tell which accounts and albums there are
		scope, _ := c.Get("scope").(string)
		examples := scope != ""
		if examples {
			req.Page.Items = service.WithoutFrame(req.Page.Items)
		}
		checked, err := service.CheckedPage(h.db, req.Page.Layout, req.Page.HTML, req.Page.Settings, req.Page.Items)
		if err != nil {
			return respondPageError(c, err)
		}
		pic := service.PagePicture{
			DisplayMode: req.DisplayMode, Width: w, Height: hgt, Colors: colors,
			Examples: examples,
		}
		if req.ImageID != 0 {
			if examples {
				return respondError(c, http.StatusForbidden, "this access key shows examples only, not your photos")
			}
			if req.Item == "" || !slices.ContainsFunc(checked.Items, func(i model.PageItem) bool { return i.ID == req.Item && i.Widget == widget.Photo }) {
				return respondError(c, http.StatusBadRequest, "item is not a photo on the page")
			}
			var img model.Image
			if err := h.db.First(&img, req.ImageID).Error; err != nil {
				return respondError(c, http.StatusNotFound, "image not found")
			}
			pic.Item, pic.Chosen = req.Item, chosenPhoto(h.conns, img)
		}
		drawn, err := h.pages.PreviewPage(c.Request().Context(), service.WidgetPage(checked), pic, req.Fresh)
		if errors.Is(err, service.ErrPhotoMissing) {
			return respondPhotoError(c, err)
		}
		if err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		answer := map[string]any{
			"image": drawn.JPEG, "width": w, "height": hgt, "boxes": drawn.Boxes, "old": drawn.Old,
		}
		if checked.Layout == widget.LayoutHTML {
			answer["items"], answer["boxes"] = checked.Items, placesOn(checked.Items, drawn.Boxes)
			answer["unseen"] = unseenOn(checked.Items, drawn.Boxes)
		}
		return c.JSON(http.StatusOK, answer)
	}
	page := service.ClassicPage(device)
	bars := ""
	if len(page.Items) == 0 && widget.HasPhoto(page.Layout) {
		// Nothing to show: the converter makes the picture from the photo alone
		page.Layout = widget.LayoutOverlay
		bars = "white"
		if req.BackgroundColor == "black" {
			bars = "black"
		}
	}
	photo, err := bindPhoto(req.Photo)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid photo")
	}
	now := time.Now()
	taken := now.AddDate(-1, -2, -3)
	pic := service.PagePicture{
		Photo: photo, Taken: service.PhotoTaken{At: &taken, Local: true},
		DisplayMode: req.DisplayMode, Width: w, Height: hgt,
		Colors: colors,
	}
	html, err := h.pages.Preview(c.Request().Context(), page, pic, bars,
		weather.CurrentWeather{Temperature: 21.5, WeatherCode: 2, Humidity: 48}, sampleEvents(now))
	if err != nil {
		return respondError(c, http.StatusInternalServerError, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]any{"html": html, "width": w, "height": hgt})
}

func chosenPhoto(conns *service.ConnectionManager, img model.Image) *service.ChosenPhoto {
	return &service.ChosenPhoto{Key: fmt.Sprint(img.ID), Load: func() (image.Image, service.PhotoTaken, error) {
		taken := service.PhotoTaken{At: img.PhotoTakenAt, Local: img.PhotoDateLocal}
		photo, err := conns.PreviewPhoto(img)
		return photo, taken, err
	}}
}

func bindPhoto(data []byte) (image.Image, error) {
	if len(data) == 0 {
		return nil, nil
	}
	photo, _, err := imageops.Decode(bytes.NewReader(data))
	return photo, err
}

// CropPosition tells where cover crops a photo.
// POST /api/crop-position  {photo (base64), width, height of the shape}
// -> {x, y}: the share of what is cut off that is cut off at the left and at
// the top. A smaller copy of the photo will do.
func (h *ImageHandler) CropPosition(c echo.Context) error {
	var req struct {
		Photo  []byte `json:"photo"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if req.Width <= 0 || req.Width > maxDisplayDim || req.Height <= 0 || req.Height > maxDisplayDim {
		return respondError(c, http.StatusBadRequest, "size out of range")
	}
	photo, err := bindPhoto(req.Photo)
	if err != nil || photo == nil {
		return respondError(c, http.StatusBadRequest, "invalid photo")
	}
	x, y := faces.Crop(photo, req.Width, req.Height)
	return c.JSON(http.StatusOK, map[string]float64{"x": x, "y": y})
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

// placesOn has the boxes count the items as they are in the HTML: those without
// a widget aren't drawn, but are there.
func placesOn(items []model.PageItem, boxes []widget.Box) []widget.Box {
	out := []widget.Box{}
	for _, box := range boxes {
		if box.Item = slices.IndexFunc(items, func(i model.PageItem) bool { return i.ID == box.ID }); box.Item >= 0 {
			out = append(out, box)
		}
	}
	return out
}

// unseenOn are the items that the HTML gives no space, which nothing in the
// picture tells: a card needs a height from around it.
func unseenOn(items []model.PageItem, boxes []widget.Box) []string {
	unseen := []string{}
	for _, item := range items {
		if !slices.ContainsFunc(boxes, func(b widget.Box) bool {
			return b.ID == item.ID && b.Width >= 8 && b.Height >= 8
		}) {
			unseen = append(unseen, item.ID)
		}
	}
	return unseen
}
