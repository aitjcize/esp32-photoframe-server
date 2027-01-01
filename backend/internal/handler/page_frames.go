package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// framePanel is what there is to know of a frame to make a page for it.
type framePanel struct {
	namedDevice
	Width       int    `json:"width"` // As it hangs
	Height      int    `json:"height"`
	DisplayType string `json:"display_type"`
	// Not for a key that only builds pages. Rotates: it changes its picture by
	// itself
	Rotates   *bool           `json:"rotates,omitempty"`
	Schedules []frameSchedule `json:"schedules,omitempty"`
}

type frameSchedule struct {
	ID   string   `json:"id"` // "" for the only one of old firmware
	Cron []string `json:"cron"`
	// Whether it gets its pictures from this server, and what it shows then
	Here bool `json:"here"`
	*service.Shown
}

// Frames lists the frames with their size and inks, for the display_type of a
// preview. Who may put pages on them also gets their schedules, and what those
// show now.
// GET /api/pages/frames
func (h *PagesHandler) Frames(c echo.Context) error {
	var devices []model.Device
	if err := h.db.Order("id").Find(&devices).Error; err != nil {
		return respondPageError(c, err)
	}
	out := []framePanel{}
	for i, named := range namedDevices(devices) {
		d := devices[i]
		w, hgt := d.Width, d.Height
		if (d.Orientation == "portrait" && w > hgt) || (d.Orientation == "landscape" && w < hgt) {
			w, hgt = hgt, w
		}
		one := framePanel{namedDevice: named, Width: w, Height: hgt, DisplayType: d.DisplayType}
		if c.Get("scope") != model.ScopePages {
			schedules, rotates, err := h.schedules(c, d)
			if err != nil {
				return respondPageError(c, err)
			}
			one.Rotates = &rotates
			for _, s := range schedules {
				shown := frameSchedule{ID: s.ID, Cron: s.Cron, Here: s.Here}
				if s.Here {
					now, err := service.ShownOn(h.db, d, s.ID)
					if err != nil {
						return respondPageError(c, err)
					}
					shown.Shown = &now
				}
				one.Schedules = append(one.Schedules, shown)
			}
		}
		out = append(out, one)
	}
	return c.JSON(http.StatusOK, out)
}

func (h *PagesHandler) schedules(c echo.Context, d model.Device) ([]service.PictureSchedule, bool, error) {
	user, _ := c.Get("user_id").(uint)
	return service.PictureSchedules(h.db, d, func(token string) bool {
		// Any the server lets the frame in with, also one of no frame
		claims, err := h.auth.ValidateToken(token)
		return err == nil && claims.IsDevice() && claims.Scope == "" && claims.UserID == user &&
			(claims.DeviceID == d.ID || claims.DeviceID == 0)
	})
}

// ShowOn has a schedule of a frame show a page from its next picture on.
// PUT /api/pages/:id/frames/:frame  body: {schedule, spots: {<id on the page>:
// {widget, settings}}}. What isn't given stays as the frame has it, and photos
// as it shows now.
func (h *PagesHandler) ShowOn(c echo.Context) error {
	pageID, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid page id")
	}
	frame, err := strconv.ParseUint(c.Param("frame"), 10, 32)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid frame id")
	}
	var req struct {
		Schedule string                `json:"schedule"`
		Spots    map[string]model.Spot `json:"spots"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	page, err := service.FindPage(h.db, uint(pageID))
	if err != nil {
		return respondPageError(c, err)
	}
	var d model.Device
	if err := h.db.First(&d, frame).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return respondError(c, http.StatusNotFound, "there is no such frame")
	} else if err != nil {
		return respondPageError(c, err)
	}
	schedules, _, err := h.schedules(c, d)
	if err != nil {
		return respondPageError(c, err)
	}
	at := slices.IndexFunc(schedules, func(s service.PictureSchedule) bool { return s.ID == req.Schedule })
	if at < 0 {
		return respondError(c, http.StatusNotFound, "the frame has no such schedule")
	}
	if !schedules[at].Here {
		return respondError(c, http.StatusConflict, "this schedule doesn't get its pictures from this server: choose This server as its source first, in the web page or the app")
	}
	had, err := service.SpotsNow(h.db, d, req.Schedule, page)
	if err != nil {
		return respondPageError(c, err)
	}
	kinds := map[string]string{}
	for id, spot := range req.Spots {
		if spot.Widget == "" {
			spot.Widget = had[id].Widget
		}
		kinds[id] = service.WidgetAt(page, id, spot)
	}
	if why, status := h.unknown(c.Request().Context(), kinds, req.Spots); why != "" {
		return respondError(c, status, why)
	}
	if err := service.ShowPage(h.db, d.ID, req.Schedule, page.ID, req.Spots); err != nil {
		return respondPageError(c, err)
	}
	if err := h.db.First(&d, d.ID).Error; err != nil {
		return respondPageError(c, err)
	}
	now, err := service.ShownOn(h.db, d, req.Schedule)
	if err != nil {
		return respondPageError(c, err)
	}
	return c.JSON(http.StatusOK, now)
}

// unknown is what is wrong with entities and calendars that aren't there: an
// agent can get one wrong, and a frame would only show a dash.
func (h *PagesHandler) unknown(ctx context.Context, kinds map[string]string, spots map[string]model.Spot) (why string, status int) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var known map[string]bool
	for id, spot := range spots {
		w := widget.Find(kinds[id])
		if w == nil {
			continue
		}
		for _, setting := range w.Settings {
			value := spot.Settings[setting.Key]
			if value == nil {
				continue
			}
			switch setting.Type {
			case widget.TypeEntity:
				if known == nil {
					client := h.homeAssistant()
					if client == nil {
						return "the server isn't connected to Home Assistant", http.StatusBadRequest
					}
					states, err := client.States(ctx)
					if err != nil {
						log.Printf("Looking up Home Assistant's entities: %v", err)
						return "Home Assistant did not answer", http.StatusBadGateway
					}
					known = map[string]bool{}
					for _, s := range states {
						known[s.EntityID] = true
					}
				}
				ids, several := value.([]any)
				if !several {
					ids = []any{value}
				}
				for _, one := range ids {
					if name, _ := one.(string); !known[name] {
						return fmt.Sprintf("there is no %v in Home Assistant", one), http.StatusBadRequest
					}
				}
			case widget.TypeCalendar:
				picked, _ := value.(map[string]any)
				connection, _ := picked["connection_id"].(float64)
				calendars, problem := h.calendars(uint(connection))
				if problem != "" {
					return problem, http.StatusBadRequest
				}
				if !slices.ContainsFunc(calendars, func(one calendarChoice) bool { return one.ID == picked["id"] }) {
					return "there is no such calendar", http.StatusBadRequest
				}
			}
		}
	}
	return "", 0
}

type calendarChoice struct {
	ID           string `json:"id"`
	ConnectionID uint   `json:"connection_id"`
	Name         string `json:"name"`
}

func (h *PagesHandler) calendars(connection uint) ([]calendarChoice, string) {
	var conn model.Connection
	if h.db.Where("source = ? AND enabled", model.SourceGoogleCalendar).First(&conn, connection).Error != nil {
		return nil, "there is no such calendar account"
	}
	svc, err := h.conns.Calendar(conn.ID)
	if err != nil {
		return nil, "the calendar account can't be used"
	}
	found, err := svc.Calendars()
	if err != nil {
		log.Printf("Listing the calendars of connection %d: %v", conn.ID, err)
		return nil, fmt.Sprintf("the calendars of %s can't be read: sign in to it again in the server", conn.Name)
	}
	out := []calendarChoice{}
	for _, one := range found {
		out = append(out, calendarChoice{one.ID, conn.ID, one.Summary})
	}
	return out, ""
}

// Choices lists what there is to show on a page besides Home Assistant: the
// calendars, and where photos can come from, with their albums. problems says
// what could not be read.
// GET /api/pages/choices
func (h *PagesHandler) Choices(c echo.Context) error {
	type album struct {
		ID     uint   `json:"id"`
		Name   string `json:"name"`
		Photos int    `json:"photos"`
	}
	type photos struct {
		Source       string  `json:"source"`
		ConnectionID *uint   `json:"connection_id,omitempty"`
		Name         string  `json:"name"`
		Albums       []album `json:"albums"`
	}
	var conns []model.Connection
	if err := h.db.Where("enabled").Order("source, id").Find(&conns).Error; err != nil {
		return respondPageError(c, err)
	}
	var albums []model.Album
	if err := h.db.Order("name").Find(&albums).Error; err != nil {
		return respondPageError(c, err)
	}
	counts := service.AlbumSummaries(h.db)
	from := func(source string, conn *uint, name string) photos {
		one := photos{source, conn, name, []album{}}
		for _, a := range albums {
			if has := counts[a.ID]; a.Source == source && has.Count > 0 && (conn == nil || a.ConnectionID != nil && *a.ConnectionID == *conn) {
				one.Albums = append(one.Albums, album{a.ID, a.Name, int(has.Count)})
			}
		}
		return one
	}
	sources := []photos{from(model.SourceGallery, nil, "Gallery")}
	calendars, problems := []calendarChoice{}, []string{}
	for _, conn := range conns {
		if conn.Source == model.SourceGoogleCalendar {
			found, problem := h.calendars(conn.ID)
			calendars = append(calendars, found...)
			if problem != "" {
				problems = append(problems, problem)
			}
		} else if model.KnownImageSource(conn.Source) && (service.PhotoChoice{Source: conn.Source}).ForAgents() {
			sources = append(sources, from(conn.Source, &conn.ID, conn.Name))
		}
	}
	return c.JSON(http.StatusOK, map[string]any{"photos": sources, "calendars": calendars, "problems": problems})
}
