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
	auth          *service.AuthService
	conns         *service.ConnectionManager
}

func NewPagesHandler(db *gorm.DB, homeAssistant func() *homeassistant.Client, auth *service.AuthService, conns *service.ConnectionManager) *PagesHandler {
	return &PagesHandler{db: db, homeAssistant: homeAssistant, auth: auth, conns: conns}
}

// ListWidgets lists the widgets with their settings, and the layouts with the
// size of widget each zone takes. home_assistant says whether there is one for
// the widgets that need it. One that somebody added says where it is from.
// GET /api/widgets
func (h *PagesHandler) ListWidgets(c echo.Context) error {
	type shown struct {
		*widget.Widget
		From string `json:"from,omitempty"`
	}
	widgets := []shown{}
	for _, w := range widget.All() {
		widgets = append(widgets, shown{w, widget.OriginOf(w.ID).From})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"widgets": widgets, "layouts": widget.Layouts(), "home_assistant": h.homeAssistant() != nil,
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

// formPage is a page with the settings there are for it as a whole, apart from
// those of its widgets.
type formPage struct {
	model.Page
	Form widget.Settings `json:"form,omitempty"`
}

func withForm(page model.Page) formPage {
	return formPage{page, widget.PageSettings(page.Layout, page.HTML)}
}

// shownPage is a page with the frames that show it.
type shownPage struct {
	formPage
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
		out = append(out, shownPage{withForm(page), frames})
	}
	return c.JSON(http.StatusOK, out)
}

// Save adds a page, or changes the one named in the path.
// POST /api/pages, PUT /api/pages/:id
// body: {name, layout, settings, items: [{zone, widget, size, color, settings}]}, or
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
		// For the page's own settings
		Settings map[string]any `json:"settings"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	saved, err := service.SavePage(h.db, uint(page), req.Name, req.Layout, req.HTML, req.Settings, req.Items)
	if err != nil {
		return respondPageError(c, err)
	}
	return c.JSON(http.StatusOK, withForm(*saved))
}

// Markup is a page of another layout as HTML, to change it freely from there.
// POST /api/pages/html  body: {layout, settings, items} -> {html}
func (h *PagesHandler) Markup(c echo.Context) error {
	var req struct {
		Layout   string           `json:"layout"`
		Settings map[string]any   `json:"settings"`
		Items    []model.PageItem `json:"items"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	html, err := service.PageMarkup(h.db, req.Layout, req.Settings, req.Items)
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
