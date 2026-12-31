package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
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
	maxPages    = 20 // of one frame
	maxPageName = 60
)

// PageChoice is a page in a request: not named (nothing changes), null, or
// its number, with 0 for the standard one.
type PageChoice struct {
	Set bool
	ID  *uint
}

// UnmarshalJSON is only called for a field that is there.
func (p *PageChoice) UnmarshalJSON(data []byte) error {
	p.Set, p.ID = true, nil
	return json.Unmarshal(data, &p.ID)
}

// PageOf is the page a frame shows, after ApplyScheduleBinding that of the
// schedule. Without one, or with one that can't be drawn, it is the standard
// page.
func PageOf(db *gorm.DB, d *model.Device) widget.Page {
	if d.PageID == nil || *d.PageID == 0 {
		return ClassicPage(d)
	}
	stored, err := FindPage(db, d.ID, *d.PageID)
	if err != nil {
		log.Printf("device %d: page %d: %v", d.ID, *d.PageID, err)
		return ClassicPage(d)
	}
	page := WidgetPage(stored)
	if err := page.Check(); err != nil {
		log.Printf("device %d: page %d: %v", d.ID, *d.PageID, err)
		return ClassicPage(d)
	}
	return page
}

// WidgetPage is a stored page to draw, without the widgets there are no more.
func WidgetPage(stored *model.FramePage) widget.Page {
	page := widget.Page{Layout: stored.Layout}
	for _, item := range stored.Items {
		if w := widget.Find(item.Widget); w != nil {
			page.Items = append(page.Items, widget.Item{Zone: item.Zone, Card: item.Size, Widget: w, Settings: item.Settings})
		}
	}
	return page
}

// CheckedPage is a page as it is stored, or what is wrong with it. unfinished
// lets widgets be without the settings they need, for a preview.
func CheckedPage(layout string, items []model.PageItem, unfinished bool) (*model.FramePage, error) {
	page := &model.FramePage{Layout: layout, Items: []model.PageItem{}}
	invalid := func(format string, args ...any) (*model.FramePage, error) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidPage, fmt.Sprintf(format, args...))
	}
	for _, item := range items {
		w := widget.Find(item.Widget)
		if w == nil {
			return invalid("there is no widget %q", item.Widget)
		}
		if !slices.Contains(w.Sizes, widget.SizeOf(layout, item.Zone)) {
			return invalid("%s can't be shown there", w.Name)
		}
		kept := map[string]any{}
		for _, setting := range w.Settings {
			value, set := item.Settings[setting.Key]
			empty := !set || value == nil || value == ""
			if list, ok := value.([]any); ok {
				empty = len(list) == 0
			}
			if err := setting.Check(value); err != nil && !(unfinished && empty) {
				return invalid("%s: %v", w.Name, err)
			}
			if !empty {
				kept[setting.Key] = value
			}
		}
		item.Settings = kept
		page.Items = append(page.Items, item)
	}
	drawn := WidgetPage(page)
	if err := drawn.Check(); err != nil {
		return invalid("%v", err)
	}
	return page, nil
}

// PagesFor lists the pages of a frame.
func PagesFor(db *gorm.DB, deviceID uint) ([]model.FramePage, error) {
	pages := []model.FramePage{}
	return pages, db.Where("device_id = ?", deviceID).Order("id").Find(&pages).Error
}

// FindPage is a page of that frame.
func FindPage(db *gorm.DB, deviceID, pageID uint) (*model.FramePage, error) {
	var page model.FramePage
	err := db.Where("device_id = ? AND id = ?", deviceID, pageID).Take(&page).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPageNotFound
	}
	return &page, err
}

// SavePage stores a new page of a frame, or changes the one numbered pageID.
func SavePage(db *gorm.DB, deviceID, pageID uint, name, layout string, items []model.PageItem) (*model.FramePage, error) {
	page, err := CheckedPage(layout, items, false)
	if err != nil {
		return nil, err
	}
	page.Name = strings.TrimSpace(name)
	if page.Name == "" || len([]rune(page.Name)) > maxPageName {
		return nil, fmt.Errorf("%w: enter a name of up to %d letters", ErrInvalidPage, maxPageName)
	}
	page.DeviceID = deviceID
	err = db.Transaction(func(tx *gorm.DB) error {
		if pageID != 0 {
			stored, err := FindPage(tx, deviceID, pageID)
			if err != nil {
				return err
			}
			page.ID, page.CreatedAt = stored.ID, stored.CreatedAt
			return tx.Save(page).Error
		}
		var count int64
		if err := tx.Model(&model.FramePage{}).Where("device_id = ?", deviceID).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxPages {
			return fmt.Errorf("%w: a frame can have up to %d pages", ErrInvalidPage, maxPages)
		}
		return tx.Create(page).Error
	})
	if err != nil {
		return nil, err
	}
	return page, nil
}

// DeletePage removes a page. What showed it goes back to what it would show
// without: the frame to the standard page, a schedule to the frame's.
func DeletePage(db *gorm.DB, deviceID, pageID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if _, err := FindPage(tx, deviceID, pageID); err != nil {
			return err
		}
		if err := tx.Model(&model.Device{}).Where("id = ? AND page_id = ?", deviceID, pageID).
			Update("page_id", nil).Error; err != nil {
			return err
		}
		if err := tx.Where("device_id = ? AND page_id = ? AND source = ''", deviceID, pageID).
			Delete(&model.DeviceScheduleBinding{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.DeviceScheduleBinding{}).Where("device_id = ? AND page_id = ?", deviceID, pageID).
			Update("page_id", nil).Error; err != nil {
			return err
		}
		return tx.Delete(&model.FramePage{}, pageID).Error
	})
}

// CheckPageChoice tells whether a frame has the page.
func CheckPageChoice(db *gorm.DB, deviceID uint, page PageChoice) error {
	if !page.Set || page.ID == nil || *page.ID == 0 {
		return nil
	}
	return errOr(FindPage(db, deviceID, *page.ID))
}

func errOr[T any](_ T, err error) error { return err }

// SetFramePage sets the page of a frame, for its schedules without their own.
func SetFramePage(db *gorm.DB, deviceID uint, page PageChoice) error {
	if !page.Set {
		return nil
	}
	if err := CheckPageChoice(db, deviceID, page); err != nil {
		return err
	}
	var id any
	if page.ID != nil && *page.ID != 0 {
		id = *page.ID
	}
	return db.Model(&model.Device{}).Where("id = ?", deviceID).Update("page_id", id).Error
}

// SetSchedulePage sets the page of a schedule: nil for the frame's. It returns
// the binding, nil if the schedule is left without one.
func SetSchedulePage(db *gorm.DB, deviceID uint, scheduleID string, page *uint) (*model.DeviceScheduleBinding, error) {
	if !model.ValidScheduleID(scheduleID) {
		return nil, fmt.Errorf("%w: schedule id must be 8 lowercase hex digits", ErrInvalidBinding)
	}
	if err := CheckPageChoice(db, deviceID, PageChoice{Set: true, ID: page}); err != nil {
		return nil, err
	}
	var b model.DeviceScheduleBinding
	err := db.Transaction(func(tx *gorm.DB) error {
		where := "device_id = ? AND schedule_id = ?"
		err := tx.Where(where, deviceID, scheduleID).Take(&b).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && page == nil {
			return nil
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			b = model.DeviceScheduleBinding{DeviceID: deviceID, ScheduleID: scheduleID, PageID: page,
				RotationOrder: model.RotationRandom, URL: storedScheduleURL(tx, deviceID, scheduleID)}
			return tx.Create(&b).Error
		}
		if err != nil {
			return err
		}
		if page == nil && b.Source == "" {
			b = model.DeviceScheduleBinding{}
			return clearScheduleBindings(tx, deviceID, []string{scheduleID})
		}
		b.PageID = page
		return tx.Model(&model.DeviceScheduleBinding{}).Where(where, deviceID, scheduleID).Update("page_id", page).Error
	})
	if err != nil || b.ScheduleID == "" {
		return nil, err
	}
	return &b, nil
}

// pagesWithCalendar are the pages that show a calendar of the connection.
func pagesWithCalendar(db *gorm.DB, connectionID uint) ([]uint, error) {
	var pages []model.FramePage
	if err := db.Find(&pages).Error; err != nil {
		return nil, err
	}
	ids := []uint{}
	for _, page := range pages {
		for _, item := range page.Items {
			for _, value := range item.Settings {
				if picked, ok := value.(map[string]any); ok && calendarConnection(picked) == connectionID {
					ids = append(ids, page.ID)
				}
			}
		}
	}
	return ids, nil
}

// calendarConnection is the account of a calendar setting, 0 for the first.
func calendarConnection(picked map[string]any) uint {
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
