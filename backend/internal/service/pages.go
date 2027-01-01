package service

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

var (
	// ErrInvalidPage is a page a client may not store (a 400).
	ErrInvalidPage  = errors.New("invalid page")
	ErrPageNotFound = errors.New("page not found")
)

const (
	maxPages    = 100
	maxPageName = 60
)

// WidgetPage is a stored page to draw, without the widgets there are no more.
func WidgetPage(stored *model.Page) widget.Page {
	page := widget.Page{Layout: stored.Layout, HTML: stored.HTML, Vacant: map[string]string{}, Settings: stored.Settings}
	for _, item := range stored.Items {
		if item.Open && item.Widget == "" {
			page.Vacant[item.ID] = labelOf(item)
		}
		if w := widget.Find(item.Widget); w != nil {
			page.Items = append(page.Items, widget.Item{
				ID: item.ID, Zone: item.Zone, Card: item.Size, Color: item.Color, Text: item.Text, Accent: item.Accent,
				Scale: item.Scale, Widget: w, Settings: item.Settings,
			})
		}
	}
	return page
}

func labelOf(item model.PageItem) string {
	if item.Label != "" {
		return item.Label
	}
	return item.ID
}

// markupItems are the places in a page's HTML. What is given for one of them,
// by its ID, is what a frame has there; one left out is empty. Without any
// they are as the page has them.
func markupItems(source string, given []model.PageItem) ([]model.PageItem, error) {
	page, err := widget.ParseMarkup(source)
	if err != nil {
		return nil, invalidPage("%v", err)
	}
	items := []model.PageItem{}
	for _, p := range page.Places {
		item := model.PageItem{
			ID: p.ID, Zone: p.Zone, Color: p.Color, Text: p.Text, Accent: p.Accent, Scale: p.Scale,
			Settings: p.Settings, Open: p.Open, Label: p.Label,
		}
		if p.Widget != nil {
			item.Widget = p.Widget.ID
		}
		if given != nil {
			at := slices.IndexFunc(given, func(g model.PageItem) bool { return g.ID == p.ID })
			if at < 0 {
				continue
			}
			item.Widget, item.Settings = given[at].Widget, given[at].Settings
		}
		items = append(items, item)
	}
	return items, nil
}

func invalidPage(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidPage, fmt.Sprintf(format, args...))
}

// checkedItem is an item with only the settings its widget has. unfinished
// lets it be without those it needs.
func checkedItem(db *gorm.DB, layout string, item model.PageItem, unfinished bool) (model.PageItem, error) {
	if item.Open && item.Widget == "" {
		item.Settings = map[string]any{}
		return item, nil // For each frame to fill
	}
	w := widget.Find(item.Widget)
	if w == nil {
		return item, invalidPage("there is no widget %q", item.Widget)
	}
	if !slices.Contains(w.Sizes, widget.SizeOf(layout, item.Zone)) {
		return item, invalidPage("%s can't be shown there", w.Name)
	}
	kept := map[string]any{}
	for _, setting := range w.Settings {
		value, empty := settingOf(item.Settings, &setting)
		if err := setting.Check(value); err != nil && !(unfinished && empty) {
			return item, invalidPage("%s: %v", w.Name, err)
		}
		if empty {
			continue
		}
		if setting.Type == widget.TypePhotos {
			choice, err := photoChoiceOf(value)
			if err == nil {
				err = choice.check(db)
			}
			// Not yet with all its source needs
			if errors.Is(err, errUnfinishedChoice) && unfinished {
				continue
			}
			if err != nil {
				return item, invalidPage("%s: %v", w.Name, err)
			}
			value = choice.setting()
		}
		kept[setting.Key] = value
	}
	item.Settings = kept
	return item, nil
}

// checkedSettings are the choices for the settings a page has of its own.
func checkedSettings(layout, html string, given map[string]any) (map[string]any, error) {
	var kept map[string]any
	for _, setting := range widget.PageSettings(layout, html) {
		value, empty := settingOf(given, &setting)
		if empty {
			continue
		}
		if err := setting.Check(value); err != nil {
			return nil, invalidPage("%v", err)
		}
		if kept == nil {
			kept = map[string]any{}
		}
		kept[setting.Key] = value
	}
	return kept, nil
}

// settingOf is the value of a setting, and whether that is none.
func settingOf(settings map[string]any, setting *widget.Setting) (any, bool) {
	value, set := settings[setting.Key]
	empty := !set || value == nil || value == ""
	if list, ok := value.([]any); ok {
		empty = len(list) == 0
	}
	if picked, ok := value.(map[string]any); ok && setting.Type == widget.TypePhotos {
		empty = picked["source"] == nil || picked["source"] == ""
	}
	return value, empty
}

// CheckedPage is a page with what a frame has on it, or what is wrong with
// it. Widgets can still be without the settings they need, for a preview. The
// items of a page of HTML are in it: those given are what a frame has there.
func CheckedPage(db *gorm.DB, layout, html string, settings map[string]any, items []model.PageItem) (*model.Page, error) {
	page := &model.Page{Layout: layout, Items: []model.PageItem{}}
	if layout == widget.LayoutHTML {
		var err error
		if items, err = markupItems(html, items); err != nil {
			return nil, err
		}
		page.HTML = html
	}
	var err error
	if page.Settings, err = checkedSettings(layout, html, settings); err != nil {
		return nil, err
	}
	for _, item := range items {
		checked, err := checkedItem(db, layout, item, true)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, checked)
	}
	drawn := WidgetPage(page)
	if err := drawn.Check(); err != nil {
		return nil, invalidPage("%v", err)
	}
	return page, nil
}

// Pages lists all pages in the order they were made, "Day at a glance" first.
func Pages(db *gorm.DB) ([]model.Page, error) {
	pages := []model.Page{}
	return pages, db.Order("position, id").Find(&pages).Error
}

// FindPage is the page of that number.
func FindPage(db *gorm.DB, id uint) (*model.Page, error) {
	var page model.Page
	err := db.Where("id = ?", id).Take(&page).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPageNotFound
	}
	return &page, err
}

var spotID = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

// WithoutFrame leaves out of a page what each frame has of its own on it.
func WithoutFrame(items []model.PageItem) []model.PageItem {
	out := slices.Clone(items)
	for i := range out {
		if w := widget.Find(out[i].Widget); w != nil {
			out[i].Settings = maps.Clone(out[i].Settings)
			for _, setting := range w.Settings {
				if setting.OfFrame() {
					delete(out[i].Settings, setting.Key)
				}
			}
		}
	}
	return out
}

// asTemplate is a page's items without what is a frame's, and with their IDs.
func asTemplate(items []model.PageItem) ([]model.PageItem, error) {
	seen := map[string]bool{}
	out := WithoutFrame(items)
	for i := range out {
		item := &out[i]
		if item.ID == "" {
			item.ID = newSpotID()
		}
		if !spotID.MatchString(item.ID) || seen[item.ID] {
			return nil, invalidPage("each widget needs an id of its own")
		}
		seen[item.ID] = true
	}
	return out, nil
}

func newSpotID() string { return strings.ToLower(rand.Text()[:8]) }

// PageMarkup is a page as HTML, to go on from there.
func PageMarkup(db *gorm.DB, layout string, settings map[string]any, items []model.PageItem) (string, error) {
	page, err := CheckedPage(db, layout, "", settings, WithoutFrame(items))
	if err != nil {
		return "", err
	}
	return widget.MarkupOf(WidgetPage(page)), nil
}

// SavePage stores a new page, or changes the one numbered id.
func SavePage(db *gorm.DB, id uint, name, layout, html string, settings map[string]any, items []model.PageItem) (*model.Page, error) {
	if layout == widget.LayoutHTML {
		items, settings = nil, nil // They are in it
	}
	items, err := asTemplate(items)
	if err != nil {
		return nil, err
	}
	page, err := CheckedPage(db, layout, html, settings, items)
	if err != nil {
		return nil, err
	}
	hasPhoto := slices.ContainsFunc(page.Items, func(i model.PageItem) bool { return i.Zone == widget.ZonePhoto })
	if widget.HasPhoto(layout) && !hasPhoto {
		return nil, invalidPage("this layout needs a photo")
	}
	page.Name = strings.TrimSpace(name)
	if page.Name == "" || len([]rune(page.Name)) > maxPageName {
		return nil, fmt.Errorf("%w: enter a name of up to %d letters", ErrInvalidPage, maxPageName)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if id != 0 {
			stored, err := FindPage(tx, id)
			if err != nil {
				return err
			}
			var other []model.PageItem
			for i, item := range page.Items {
				// What frames have there is for the widget it was
				if !slices.ContainsFunc(stored.Items, func(was model.PageItem) bool {
					return was.ID == item.ID && was.Widget != item.Widget
				}) {
					continue
				}
				if other = append(other, item); layout != widget.LayoutHTML {
					page.Items[i].ID = newSpotID()
				}
			}
			if layout == widget.LayoutHTML {
				if err := forgetSpots(tx, id, other); err != nil {
					return err
				}
			}
			if err := forgetChoices(tx, id, page); err != nil {
				return err
			}
			page.ID, page.CreatedAt, page.Position = stored.ID, stored.CreatedAt, stored.Position
			return tx.Save(page).Error
		}
		var count int64
		if err := tx.Model(&model.Page{}).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxPages {
			return fmt.Errorf("%w: there can be up to %d pages", ErrInvalidPage, maxPages)
		}
		return tx.Create(page).Error
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

// DeletePage removes a page, unless a frame shows it.
func DeletePage(db *gorm.DB, id uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		page, err := FindPage(tx, id)
		if err != nil {
			return err
		}
		if users, err := FramesShowingPage(tx, id); err != nil {
			return err
		} else if len(users) > 0 {
			return &InUseError{What: fmt.Sprintf("the page %q", page.Name), Devices: users}
		}
		// Where another source is shown now, it was only remembered
		for _, table := range []any{&model.Device{}, &model.DeviceScheduleBinding{}} {
			if err := tx.Model(table).Where("page_id = ?", id).Update("page_id", nil).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("schedule_id LIKE ?", roundsOf(id)).Delete(&model.DeviceRoundImage{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Page{}, id).Error
	})
}

// connectionOf is the connection_id of a setting, 0 for the first or any.
func connectionOf(picked map[string]any) uint {
	switch id := picked["connection_id"].(type) {
	case *uint: // From a frame's settings
		if id != nil {
			return *id
		}
	case float64: // From a page
		return uint(id)
	}
	return 0
}

// asJSON is a value as it comes back from the database.
func asJSON(in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
