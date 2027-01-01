package handler

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
)

// PagesHandler has the pages and what can be put on them.
type PagesHandler struct {
	db            *gorm.DB
	homeAssistant func() *homeassistant.Client
}

func NewPagesHandler(db *gorm.DB, homeAssistant func() *homeassistant.Client) *PagesHandler {
	return &PagesHandler{db: db, homeAssistant: homeAssistant}
}

// ListWidgets lists the widgets with their settings, and the layouts with the
// size of widget each zone takes. home_assistant says whether there is one for
// the widgets that need it.
// GET /api/widgets
func (h *PagesHandler) ListWidgets(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]any{
		"widgets": widget.All(), "layouts": widget.Layouts(), "home_assistant": h.homeAssistant() != nil,
	})
}

// respondPageError answers for a page that couldn't be stored or used.
func respondPageError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrInvalidPage):
		// Shown where the page is edited, which says what it is about
		what := strings.TrimPrefix(err.Error(), service.ErrInvalidPage.Error()+": ")
		return respondError(c, http.StatusBadRequest, strings.ToUpper(what[:1])+what[1:])
	case errors.Is(err, service.ErrInvalidBinding):
		return respondError(c, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrPageNotFound):
		return respondError(c, http.StatusNotFound, err.Error())
	}
	return respondError(c, http.StatusInternalServerError, err.Error())
}

// shownPage is a page with the frames that show it.
type shownPage struct {
	model.Page
	Devices []pageFrame `json:"devices"`
}

type pageFrame struct {
	namedDevice
	// Something on the page is left out for want of a setting: it was added
	// after the frame was set up
	Unfinished bool `json:"unfinished,omitempty"`
}

type namedDevice struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// List lists the pages, each with the frames that show it.
// GET /api/pages
func (h *PagesHandler) List(c echo.Context) error {
	pages, err := service.Pages(h.db)
	if err != nil {
		return respondPageError(c, err)
	}
	shows, err := service.FramesByPage(h.db)
	if err != nil {
		return respondPageError(c, err)
	}
	out := []shownPage{}
	for _, page := range pages {
		frames := []pageFrame{}
		for _, d := range shows[page.ID] {
			frames = append(frames, pageFrame{namedDevices([]model.Device{d.Device})[0], d.Unfinished})
		}
		out = append(out, shownPage{page, frames})
	}
	return c.JSON(http.StatusOK, out)
}

// Frames lists what there is to make pages for: each frame's name, its size as
// it hangs, and its inks, for the display_type of a preview.
// GET /api/pages/frames -> [{id, name, width, height, display_type}]
func (h *PagesHandler) Frames(c echo.Context) error {
	var devices []model.Device
	if err := h.db.Order("id").Find(&devices).Error; err != nil {
		return respondPageError(c, err)
	}
	type panel struct {
		namedDevice
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		DisplayType string `json:"display_type"`
	}
	out := []panel{}
	for i, named := range namedDevices(devices) {
		d := devices[i]
		w, hgt := d.Width, d.Height
		if (d.Orientation == "portrait" && w > hgt) || (d.Orientation == "landscape" && w < hgt) {
			w, hgt = hgt, w
		}
		out = append(out, panel{named, w, hgt, d.DisplayType})
	}
	return c.JSON(http.StatusOK, out)
}

// Save adds a page, or changes the one named in the path.
// POST /api/pages, PUT /api/pages/:id
// body: {name, layout, items: [{zone, widget, size, color, settings}]}, or
// {name, layout: "html", html}: see
// skills/photoframe-pages/PAGE_HTML.md
func (h *PagesHandler) Save(c echo.Context) error {
	var page uint64
	if number := c.Param("id"); number != "" {
		var err error
		if page, err = strconv.ParseUint(number, 10, 32); err != nil || page == 0 {
			return respondError(c, http.StatusBadRequest, "invalid page id")
		}
	}
	var req struct {
		Name   string           `json:"name"`
		Layout string           `json:"layout"`
		Items  []model.PageItem `json:"items"`
		HTML   string           `json:"html"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	saved, err := service.SavePage(h.db, uint(page), req.Name, req.Layout, req.HTML, req.Items)
	if err != nil {
		return respondPageError(c, err)
	}
	return c.JSON(http.StatusOK, saved)
}

// Markup is a page of another layout as HTML, to change it freely from there.
// POST /api/pages/html  body: {layout, items} -> {html}
func (h *PagesHandler) Markup(c echo.Context) error {
	var req struct {
		Layout string           `json:"layout"`
		Items  []model.PageItem `json:"items"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	html, err := service.PageMarkup(h.db, req.Layout, req.Items)
	if err != nil {
		return respondPageError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{"html": html})
}

// Delete removes a page; a 409 names the frames that show it.
// DELETE /api/pages/:id
func (h *PagesHandler) Delete(c echo.Context) error {
	page, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid page id")
	}
	if err := service.DeletePage(h.db, uint(page)); err != nil {
		if handled, e := respondInUse(c, err); handled {
			return e
		}
		return respondPageError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "deleted"})
}

type entity struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListEntities lists what there is in Home Assistant to pick from, of the kinds
// in ?domain=sensor,binary_sensor or all. connected is false when the server
// has no Home Assistant.
// GET /api/home-assistant/entities
func (h *PagesHandler) ListEntities(c echo.Context) error {
	client := h.homeAssistant()
	if client == nil {
		return c.JSON(http.StatusOK, map[string]any{"connected": false, "entities": []entity{}})
	}
	ctx, cancel := context.WithTimeout(c.Request().Context(), 20*time.Second)
	defer cancel()
	states, err := client.States(ctx)
	if err != nil {
		log.Printf("Listing Home Assistant's entities: %v", err)
		for _, known := range []error{homeassistant.ErrAddress, homeassistant.ErrToken} {
			if errors.Is(err, known) {
				return respondError(c, http.StatusBadGateway, known.Error())
			}
		}
		return respondError(c, http.StatusBadGateway, "Home Assistant did not answer")
	}
	domains := []string{}
	if asked := c.QueryParam("domain"); asked != "" {
		domains = strings.Split(asked, ",")
	}
	found := []entity{}
	for _, s := range states {
		if len(domains) == 0 || slices.Contains(domains, homeassistant.Domain(s.EntityID)) {
			found = append(found, entity{s.EntityID, s.Name()})
		}
	}
	slices.SortFunc(found, func(a, b entity) int {
		if by := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); by != 0 {
			return by
		}
		return strings.Compare(a.ID, b.ID)
	})
	return c.JSON(http.StatusOK, map[string]any{"connected": true, "entities": found})
}
