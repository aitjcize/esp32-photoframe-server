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

// PagesHandler has the pages of frames and what can be put on them.
type PagesHandler struct {
	db            *gorm.DB
	homeAssistant func() *homeassistant.Client
}

func NewPagesHandler(db *gorm.DB, homeAssistant func() *homeassistant.Client) *PagesHandler {
	return &PagesHandler{db: db, homeAssistant: homeAssistant}
}

// ListWidgets lists the widgets with their settings, and the layouts with the
// size of widget each zone takes.
// GET /api/widgets
func (h *PagesHandler) ListWidgets(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]any{"widgets": widget.All(), "layouts": widget.Layouts()})
}

// respondPageError answers for a page that couldn't be stored or used.
func respondPageError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, service.ErrInvalidPage), errors.Is(err, service.ErrInvalidBinding):
		return respondError(c, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrPageNotFound):
		return respondError(c, http.StatusNotFound, err.Error())
	}
	return respondError(c, http.StatusInternalServerError, err.Error())
}

// frameOf is the frame a request is about, 0 when it was answered.
func (h *PagesHandler) frameOf(c echo.Context) (uint, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		return 0, respondError(c, http.StatusBadRequest, "invalid device id")
	}
	var device model.Device
	if err := h.db.Select("id").First(&device, id).Error; err != nil {
		return 0, respondError(c, http.StatusNotFound, "device not found")
	}
	return device.ID, nil
}

// List lists the pages of a frame.
// GET /api/devices/:id/pages
func (h *PagesHandler) List(c echo.Context) error {
	id, err := h.frameOf(c)
	if id == 0 {
		return err
	}
	pages, err := service.PagesFor(h.db, id)
	if err != nil {
		return respondPageError(c, err)
	}
	return c.JSON(http.StatusOK, pages)
}

// Save adds a page, or changes the one named in the path.
// POST /api/devices/:id/pages, PUT /api/devices/:id/pages/:page
// body: {name, layout, items: [{zone, widget, size, settings}]}
func (h *PagesHandler) Save(c echo.Context) error {
	id, err := h.frameOf(c)
	if id == 0 {
		return err
	}
	var page uint64
	if number := c.Param("page"); number != "" {
		if page, err = strconv.ParseUint(number, 10, 32); err != nil || page == 0 {
			return respondError(c, http.StatusBadRequest, "invalid page id")
		}
	}
	var req struct {
		Name   string           `json:"name"`
		Layout string           `json:"layout"`
		Items  []model.PageItem `json:"items"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	saved, err := service.SavePage(h.db, id, uint(page), req.Name, req.Layout, req.Items)
	if err != nil {
		return respondPageError(c, err)
	}
	return c.JSON(http.StatusOK, saved)
}

// Delete removes a page.
// DELETE /api/devices/:id/pages/:page
func (h *PagesHandler) Delete(c echo.Context) error {
	id, err := h.frameOf(c)
	if id == 0 {
		return err
	}
	page, err := strconv.ParseUint(c.Param("page"), 10, 32)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid page id")
	}
	if err := service.DeletePage(h.db, id, uint(page)); err != nil {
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
