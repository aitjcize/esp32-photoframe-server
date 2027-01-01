package service

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// Shown is what a frame shows on one of its schedules.
type Shown struct {
	Source string                `json:"source"`
	PageID *uint                 `json:"page_id,omitempty"`
	Photos *PhotoChoice          `json:"photos,omitempty"` // Without a page
	Spots  map[string]model.Spot `json:"spots,omitempty"`  // What it has on the page
}

// ForAgents reports whether an agent may have a frame show photos from there.
// AI pictures cost money with each one, and the server would open any address.
func (c PhotoChoice) ForAgents() bool {
	return c.Source != model.SourceAIGeneration && c.Source != model.SourceURLProxy
}

// forAgents is a choice without prompts and addresses: an address can have a
// password in it.
func (c PhotoChoice) forAgents() PhotoChoice {
	c.AIProvider, c.AIModel, c.AIPrompt, c.ImageURLs = "", "", "", nil
	return c
}

// photosOf is the photos a frame shows without a page, nil with one.
func photosOf(db *gorm.DB, d *model.Device) *PhotoChoice {
	if d.Source == "" || d.Source == model.SourcePage {
		return nil
	}
	return &PhotoChoice{Source: d.Source, ConnectionID: d.ImageConnectionID, RotationOrder: d.RotationOrder, Collage: d.EnableCollage,
		AlbumIDs: SelectedAlbumIDs(db, d, d.Source, d.ImageConnectionID)}
}

// ShownOn tells what a frame shows on a schedule, for an agent.
func ShownOn(db *gorm.DB, d model.Device, schedule string) (Shown, error) {
	ApplyScheduleBinding(db, &d, schedule)
	out := Shown{Source: d.Source}
	if photos := photosOf(db, &d); photos != nil {
		kept := photos.forAgents()
		out.Photos = &kept
	}
	if d.Source != model.SourcePage || d.PageID == nil {
		return out, nil
	}
	out.PageID = d.PageID
	spots, err := spotsOf(db, d.ID, d.ScheduleID, *d.PageID)
	if err != nil {
		return out, err
	}
	out.Spots = map[string]model.Spot{}
	page, err := FindPage(db, *d.PageID)
	if err != nil {
		return out, err
	}
	for id, spot := range spots {
		if id == model.WholePage {
			out.Spots[id] = spot
			continue
		}
		settings := map[string]any{} // Only what is known not to be private
		if w := widget.Find(WidgetAt(page, id, spot)); w != nil {
			for _, setting := range w.Settings {
				value, set := spot.Settings[setting.Key]
				if !set || setting.Type == widget.TypePlace { // Where the user lives
					continue
				}
				if setting.Type == widget.TypePhotos {
					choice, err := photoChoiceOf(value)
					if err != nil {
						return out, err
					}
					value = choice.forAgents().setting()
				}
				settings[setting.Key] = value
			}
		}
		out.Spots[id] = model.Spot{Widget: spot.Widget, Settings: settings}
	}
	return out, nil
}

// WidgetAt is the widget a frame with this spot has in a place of a page.
func WidgetAt(page *model.Page, id string, spot model.Spot) string {
	if spot.Widget != "" {
		return spot.Widget
	}
	for _, item := range page.Items {
		if item.ID == id {
			return item.Widget
		}
	}
	return ""
}

// SpotsNow is what a frame has on a page, or would have on it for a schedule.
func SpotsNow(db *gorm.DB, d model.Device, schedule string, page *model.Page) (map[string]model.Spot, error) {
	spots, err := spotsOf(db, d.ID, schedule, page.ID)
	if err != nil || spots != nil {
		return spots, err
	}
	ApplyScheduleBinding(db, &d, schedule)
	if d.PageID == nil || *d.PageID != page.ID {
		return nil, nil
	}
	// The frame's own, which the schedule had none besides
	return spotsOf(db, d.ID, d.ScheduleID, page.ID)
}

// ShowPage has a schedule of a frame show a page, "" for a frame without
// schedules. given is what to have on it: the rest stays as the frame has it,
// and photos and the place for the weather are those it shows already.
func ShowPage(db *gorm.DB, device uint, schedule string, page uint, given map[string]model.Spot) error {
	// As they are now: looking up what was given can have taken a while
	return db.Transaction(func(tx *gorm.DB) error {
		var d model.Device
		if err := tx.First(&d, device).Error; err != nil {
			return err
		}
		found, err := FindPage(tx, page)
		if err != nil {
			return err
		}
		return showPage(tx, d, schedule, found, given)
	})
}

func showPage(db *gorm.DB, d model.Device, schedule string, page *model.Page, given map[string]model.Spot) error {
	spots, err := SpotsNow(db, d, schedule, page)
	if err != nil {
		return err
	}
	now := d
	ApplyScheduleBinding(db, &now, schedule)
	if spots == nil {
		spots = map[string]model.Spot{}
	}
	for id, spot := range given {
		if id == model.WholePage {
			own := maps.Clone(spots[id].Settings)
			if own == nil {
				own = map[string]any{}
			}
			for key, value := range spot.Settings {
				if !slices.ContainsFunc(widget.PageSettings(page.Layout, page.HTML), func(s widget.Setting) bool { return s.Key == key }) {
					return invalidPage("the page has no setting %q of its own", key)
				}
				own[key] = value
			}
			spots[id] = model.Spot{Settings: own}
			continue
		}
		if !slices.ContainsFunc(page.Items, func(i model.PageItem) bool { return i.ID == id }) {
			return invalidPage("there is no %q on the page", id)
		}
		had := spots[id]
		if spot.Widget == "" {
			spot.Widget = had.Widget
		}
		kind := WidgetAt(page, id, spot)
		if err := allowed(widget.Find(kind), id, spot.Settings); err != nil {
			return err
		}
		if kind == WidgetAt(page, id, had) {
			settings := maps.Clone(had.Settings)
			if settings == nil {
				settings = map[string]any{}
			}
			maps.Copy(settings, spot.Settings)
			spot.Settings = settings
		}
		spots[id] = spot
	}
	before, err := shownBefore(db, &now)
	if err != nil {
		return err
	}
	var missing []string
	for _, item := range page.Items {
		shown, on := onSpot(page.Layout, item, spots[item.ID])
		w := widget.Find(shown.Widget)
		if !on || w == nil {
			continue
		}
		for _, setting := range w.Settings {
			if _, empty := settingOf(shown.Settings, &setting); !empty || !setting.Required {
				continue
			}
			spot := spots[item.ID]
			spot.Settings = maps.Clone(spot.Settings)
			if spot.Settings == nil {
				spot.Settings = map[string]any{}
			}
			if value, known := before[setting.Type]; known {
				spot.Settings[setting.Key] = value
			} else {
				missing = append(missing, fmt.Sprintf("%s for %s (%s)", setting.Key, item.ID, w.ID))
			}
			spots[item.ID] = spot
		}
	}
	if len(missing) > 0 {
		return invalidPage("still to choose: %s", strings.Join(missing, ", "))
	}
	choice := PageChoice{ID: &page.ID, Spots: &spots}
	if schedule == "" {
		_, err = SetDevicePage(db, d.ID, model.SourcePage, choice)
		return err
	}
	_, err = SetScheduleBinding(db, d.ID, schedule, model.SourcePage, nil, now.RotationOrder, nil, nil, nil, choice)
	return err
}

// allowed reports what of these settings an agent may not choose, or the widget
// doesn't have: one of those could become another's when the page changes.
func allowed(w *widget.Widget, id string, settings map[string]any) error {
	for key, value := range settings {
		at := -1
		if w != nil {
			at = slices.IndexFunc(w.Settings, func(s widget.Setting) bool { return s.Key == key })
		}
		if at < 0 {
			return invalidPage("what is in %s has no setting %q", id, key)
		}
		if w.Settings[at].Type != widget.TypePhotos {
			continue
		}
		choice, err := photoChoiceOf(value)
		if err != nil {
			return invalidPage("%v", err)
		}
		if !choice.ForAgents() {
			return invalidPage("photos from %s can only be chosen in the server's web page or the app", choice.Source)
		}
	}
	return nil
}

// shownBefore is where the photos come from that a frame shows now, and the
// place of its weather, by the type of setting. Photos an agent may not choose
// are not among them: on a page with several they would cost several times.
func shownBefore(db *gorm.DB, now *model.Device) (map[string]any, error) {
	out := map[string]any{}
	if now.WeatherLat != 0 || now.WeatherLon != 0 {
		out[widget.TypePlace] = map[string]any{"lat": now.WeatherLat, "lon": now.WeatherLon}
	}
	photos := photosOf(db, now)
	if now.Source == model.SourcePage {
		page, err := PageToShow(db, now)
		if errors.Is(err, ErrPageNotFound) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		for _, item := range slices.Backward(page.Items) { // So that the first counts
			w := widget.Find(item.Widget)
			if w == nil {
				continue
			}
			for _, setting := range w.Settings {
				value, empty := settingOf(item.Settings, &setting)
				if empty {
					continue
				}
				switch setting.Type {
				case widget.TypePlace:
					out[setting.Type] = value
				case widget.TypePhotos:
					choice, err := photoChoiceOf(value)
					if err != nil {
						return nil, err
					}
					photos = &choice
				}
			}
		}
	}
	if photos != nil && photos.ForAgents() {
		out[widget.TypePhotos] = photos.setting()
	}
	return out, nil
}
