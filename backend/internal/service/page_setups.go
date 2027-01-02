package service

import (
	"errors"
	"maps"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// onSpot is an item of a page as a frame has it, false when it left the spot
// empty.
func onSpot(layout string, item model.PageItem, spot model.Spot) (model.PageItem, bool) {
	swapped := spot.Widget != "" && spot.Widget != item.Widget
	if swapped && item.Zone != widget.ZonePhoto {
		if spot.Widget == model.NoWidget {
			return item, false
		}
		// The page's own, should the layout have changed since
		w := widget.Find(spot.Widget)
		if w == nil || !slices.Contains(w.Sizes, widget.SizeOf(layout, item.Zone)) {
			return item, true
		}
		item.Widget, item.Settings = spot.Widget, nil
	}
	settings := maps.Clone(item.Settings)
	if settings == nil {
		settings = map[string]any{}
	}
	maps.Copy(settings, spot.Settings)
	item.Settings = settings
	return item, true
}

// needsSetup reports whether an item is still without something its widget
// can't do without.
func needsSetup(item model.PageItem) bool {
	w := widget.Find(item.Widget)
	return w != nil && slices.ContainsFunc(w.Settings, func(s widget.Setting) bool {
		_, empty := settingOf(item.Settings, &s)
		return s.Required && empty
	})
}

// SetUp is the page as a frame shows it, with those of its widgets that have
// all they need; whole is false when one doesn't.
func SetUp(page *model.Page, spots map[string]model.Spot) (shown *model.Page, whole bool) {
	out := *page
	out.Items, whole = []model.PageItem{}, true
	if own := spots[model.WholePage].Settings; len(own) > 0 {
		out.Settings = maps.Clone(page.Settings)
		if out.Settings == nil {
			out.Settings = map[string]any{}
		}
		maps.Copy(out.Settings, own)
	}
	for _, item := range page.Items {
		item, on := onSpot(page.Layout, item, spots[item.ID])
		switch {
		case !on:
		case needsSetup(item):
			whole = false
		default:
			out.Items = append(out.Items, item)
		}
	}
	return &out, whole
}

// checkedSpots is what a frame has on a page as it is stored: no more than
// what differs from the page, or what is wrong with it.
func checkedSpots(db *gorm.DB, page *model.Page, spots map[string]model.Spot) (map[string]model.Spot, error) {
	out := map[string]model.Spot{}
	if own, err := checkedSettings(page.Layout, page.HTML, spots[model.WholePage].Settings); err != nil {
		return nil, err
	} else if own != nil {
		out[model.WholePage] = model.Spot{Settings: own}
	}
	drawn := &model.Page{Layout: page.Layout, HTML: page.HTML}
	for _, item := range page.Items {
		spot := spots[item.ID]
		if spot.Widget == item.Widget {
			spot.Widget = ""
		}
		if spot.Widget == model.NoWidget {
			if item.Zone == widget.ZonePhoto {
				return nil, invalidPage("there has to be a photo to put the others on")
			}
			out[item.ID] = model.Spot{Widget: model.NoWidget}
			continue
		}
		if spot.Widget != "" && (item.Zone == widget.ZonePhoto || widget.Find(spot.Widget) == nil) {
			return nil, invalidPage("%q can't be shown there", spot.Widget)
		}
		shown, _ := onSpot(page.Layout, item, spot)
		if spot.Widget != "" && shown.Widget != spot.Widget {
			return nil, invalidPage("%s can't be shown there", widget.Find(spot.Widget).Name)
		}
		checked, err := checkedItem(db, page.Layout, shown, false)
		if err != nil {
			return nil, err
		}
		drawn.Items = append(drawn.Items, checked)
		kept := map[string]any{}
		for key := range spot.Settings {
			if value, set := checked.Settings[key]; set {
				kept[key] = value
			} else if _, had := item.Settings[key]; had && spot.Widget == "" {
				kept[key] = nil // Cleared, where the page has something
			}
		}
		if spot.Widget != "" || len(kept) > 0 {
			out[item.ID] = model.Spot{Widget: spot.Widget, Settings: kept}
		}
	}
	whole := WidgetPage(drawn)
	if err := whole.Check(); err != nil {
		return nil, invalidPage("%v", err)
	}
	return out, nil
}

// forgetSpots drops what frames have of a page's own widgets in places that
// have another one now. What they put in a placeholder themselves stays.
func forgetSpots(tx *gorm.DB, pageID uint, items []model.PageItem) error {
	if len(items) == 0 {
		return nil
	}
	var setups []model.PageSetup
	if err := tx.Where("page_id = ?", pageID).Find(&setups).Error; err != nil {
		return err
	}
	for _, setup := range setups {
		had := len(setup.Spots)
		maps.DeleteFunc(setup.Spots, func(id string, spot model.Spot) bool {
			return slices.ContainsFunc(items, func(item model.PageItem) bool {
				return item.ID == id && (spot.Widget == "" || spot.Widget == model.NoWidget && !item.Open)
			})
		})
		if len(setup.Spots) == had {
			continue
		}
		if err := saveSpots(tx, &setup); err != nil {
			return err
		}
	}
	return nil
}

func saveSpots(tx *gorm.DB, setup *model.PageSetup) error {
	return tx.Model(&model.PageSetup{}).
		Where("device_id = ? AND schedule_id = ? AND page_id = ?", setup.DeviceID, setup.ScheduleID, setup.PageID).
		Select("spots").Updates(setup).Error
}

// forgetChoices drops what frames chose for the page's own settings that those
// no longer have, such as an option that is gone, or all of a setting.
func forgetChoices(tx *gorm.DB, id uint, page *model.Page) error {
	form := widget.PageSettings(page.Layout, page.HTML)
	var setups []model.PageSetup
	if err := tx.Where("page_id = ?", id).Find(&setups).Error; err != nil {
		return err
	}
	for _, setup := range setups {
		chosen := setup.Spots[model.WholePage].Settings
		had := len(chosen)
		maps.DeleteFunc(chosen, func(key string, value any) bool {
			i := slices.IndexFunc(form, func(s widget.Setting) bool { return s.Key == key })
			return i < 0 || form[i].Check(value) != nil
		})
		if len(chosen) == had {
			continue
		}
		if len(chosen) == 0 {
			delete(setup.Spots, model.WholePage)
		}
		if err := saveSpots(tx, &setup); err != nil {
			return err
		}
	}
	return nil
}

// PageChoice is a page picked as a source, with what to show on it: nil keeps
// what is stored.
type PageChoice struct {
	ID    *uint
	Spots *map[string]model.Spot
}

// setPage checks and stores the choice for a frame, or for one of its
// schedules, that has now as its page. It returns the page it has then.
func setPage(tx *gorm.DB, deviceID uint, scheduleID, source string, now *uint, choice PageChoice) (*uint, error) {
	id := choice.ID
	if id == nil {
		id = now
	}
	if source != model.SourcePage {
		return now, nil // What was shown is only remembered
	}
	if id == nil {
		return nil, invalidPage("choose a page")
	}
	page, err := FindPage(tx, *id)
	if err != nil {
		return nil, err
	}
	if choice.Spots == nil {
		return id, nil
	}
	spots, err := checkedSpots(tx, page, *choice.Spots)
	if err != nil {
		return nil, err
	}
	setup := model.PageSetup{DeviceID: deviceID, ScheduleID: scheduleID, PageID: *id, Spots: spots}
	if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&setup).Error; err != nil {
		return nil, err
	}
	return id, forgetRounds(tx, deviceID, page)
}

// SetDevicePage is setPage for the frame's own source.
func SetDevicePage(db *gorm.DB, deviceID uint, source string, choice PageChoice) (id *uint, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		var device model.Device
		if err := tx.Select("id", "page_id").First(&device, deviceID).Error; err != nil {
			return err
		}
		if id, err = setPage(tx, deviceID, "", source, device.PageID, choice); err != nil {
			return err
		}
		fields := map[string]any{"page_id": id}
		if source == model.SourcePage {
			// At once, so that the page can't be deleted in between
			fields["source"], fields["image_connection_id"] = source, nil
		}
		return tx.Model(&device).Updates(fields).Error
	})
	return id, err
}

// forgetRounds drops the rounds of photos a frame no longer has on a page.
func forgetRounds(tx *gorm.DB, deviceID uint, page *model.Page) error {
	var setups []model.PageSetup
	if err := tx.Where("device_id = ? AND page_id = ?", deviceID, page.ID).Find(&setups).Error; err != nil {
		return err
	}
	keep := []string{""}
	for _, setup := range setups {
		shown, _ := SetUp(page, setup.Spots)
		for _, item := range shown.Items {
			if item.Widget != widget.Photo {
				continue
			}
			if choice, err := photoChoiceOf(item.Settings["photos"]); err == nil {
				keep = append(keep, choice.round(page.ID))
			}
		}
	}
	return tx.Where("device_id = ? AND schedule_id LIKE ? AND schedule_id NOT IN ?", deviceID, roundsOf(page.ID), keep).
		Delete(&model.DeviceRoundImage{}).Error
}

// PageSetupsFor lists what frames have on pages, by frame.
func PageSetupsFor(db *gorm.DB, deviceIDs []uint) (map[uint][]model.PageSetup, error) {
	var setups []model.PageSetup
	if err := db.Where("device_id IN ?", deviceIDs).Order("device_id, schedule_id, page_id").Find(&setups).Error; err != nil {
		return nil, err
	}
	out := map[uint][]model.PageSetup{}
	for _, setup := range setups {
		out[setup.DeviceID] = append(out[setup.DeviceID], setup)
	}
	return out, nil
}

func spotsOf(db *gorm.DB, deviceID uint, scheduleID string, pageID uint) (map[string]model.Spot, error) {
	var setup model.PageSetup
	err := db.Where("device_id = ? AND schedule_id = ? AND page_id = ?", deviceID, scheduleID, pageID).Limit(1).Find(&setup).Error
	return setup.Spots, err
}

// PageToShow is the page of a frame whose source is a page, as it has it.
// After ApplyScheduleBinding it is that of the schedule.
func PageToShow(db *gorm.DB, d *model.Device) (*model.Page, error) {
	if d.PageID == nil {
		return nil, ErrPageNotFound
	}
	page, err := FindPage(db, *d.PageID)
	if err != nil {
		return nil, err
	}
	spots, err := spotsOf(db, d.ID, d.ScheduleID, page.ID)
	if err != nil {
		return nil, err
	}
	shown, _ := SetUp(page, spots)
	return shown, nil
}

// Unfinished reports whether a frame lacks something on a page it shows, for
// itself or for a schedule.
func Unfinished(db *gorm.DB, page *model.Page, d model.Device) (bool, error) {
	bindings, err := ScheduleBindingsFor(db, []uint{d.ID})
	if err != nil {
		return false, err
	}
	shows := []model.DeviceScheduleBinding{{Source: d.Source, PageID: d.PageID}}
	for _, b := range append(shows, bindings[d.ID]...) {
		if b.Source != model.SourcePage || b.PageID == nil || *b.PageID != page.ID {
			continue
		}
		spots, err := spotsOf(db, d.ID, b.ScheduleID, page.ID)
		if err != nil {
			return false, err
		}
		if _, whole := SetUp(page, spots); !whole {
			return true, nil
		}
	}
	return false, nil
}

// pageToPush is a page as the frame has it, or else one of its schedules.
func pageToPush(db *gorm.DB, deviceID, pageID uint) (*model.Page, error) {
	page, err := FindPage(db, pageID)
	if err != nil {
		return nil, err
	}
	var setup model.PageSetup
	if err := db.Where("device_id = ? AND page_id = ?", deviceID, pageID).Order("schedule_id").Limit(1).Find(&setup).Error; err != nil {
		return nil, err
	}
	shown, _ := SetUp(page, setup.Spots)
	return shown, nil
}

// pagesShown are the pages a frame shows: on that schedule if given, or else on
// any. What is kept for a schedule that gets its pictures elsewhere isn't shown.
func pagesShown(db *gorm.DB, d model.Device, schedule *string) ([]*model.Page, error) {
	serving, known := servingSchedules(d.DeviceConfig)
	var shows []model.Device
	if schedule != nil {
		if known && *schedule != "" && !serving[*schedule] {
			return nil, nil
		}
		ApplyScheduleBinding(db, &d, *schedule)
		shows = append(shows, d)
	} else {
		bindings, err := ScheduleBindingsFor(db, []uint{d.ID})
		if err != nil {
			return nil, err
		}
		bound := map[string]bool{}
		for _, b := range bindings[d.ID] {
			if known && !serving[b.ScheduleID] {
				continue
			}
			bound[b.ScheduleID] = true
			shows = append(shows, model.Device{ID: d.ID, ScheduleID: b.ScheduleID, Source: b.Source, PageID: b.PageID})
		}
		// The frame's own is what schedules without one of theirs show
		own := !known
		for id := range serving {
			own = own || !bound[id]
		}
		if own {
			shows = append([]model.Device{d}, shows...)
		}
	}
	var pages []*model.Page
	for _, one := range shows {
		if one.Source != model.SourcePage {
			continue
		}
		page, err := PageToShow(db, &one)
		if err != nil && !errors.Is(err, ErrPageNotFound) {
			return nil, err
		}
		if err == nil {
			pages = append(pages, page)
		}
	}
	return pages, nil
}

// setupKey is a frame's own source, or that of one of its schedules.
type setupKey struct {
	device   uint
	schedule string
}

// onPages finds who shows a page that has the connection, or one of the
// albums, on it.
func onPages(db *gorm.DB, connection *uint, albums []uint) (map[setupKey]bool, error) {
	out := map[setupKey]bool{}
	var setups []model.PageSetup
	err := db.Table("page_setups s").Select("s.*").
		Joins("LEFT JOIN devices d ON s.schedule_id = '' AND d.id = s.device_id AND d.source = ? AND d.page_id = s.page_id", model.SourcePage).
		Joins("LEFT JOIN device_schedule_bindings b ON b.device_id = s.device_id AND b.schedule_id = s.schedule_id AND b.source = ? AND b.page_id = s.page_id", model.SourcePage).
		Where("ifnull(d.id, b.device_id) IS NOT NULL").Find(&setups).Error
	if err != nil {
		return nil, err
	}
	pages, err := Pages(db)
	if err != nil {
		return nil, err
	}
	for _, setup := range setups {
		at := slices.IndexFunc(pages, func(p model.Page) bool { return p.ID == setup.PageID })
		if at < 0 {
			continue
		}
		// Not what is kept of a widget the page has no more
		shown, _ := SetUp(&pages[at], setup.Spots)
		for _, item := range shown.Items {
			for _, value := range item.Settings {
				if _, uses := without(value, connection, albums); uses {
					out[setupKey{setup.DeviceID, setup.ScheduleID}] = true
				}
			}
		}
	}
	return out, nil
}

// without is a setting without the connection and albums, nil if it has to be
// chosen again.
func without(value any, connection *uint, albums []uint) (left any, changed bool) {
	picked, ok := value.(map[string]any)
	if !ok {
		return value, false
	}
	if connection != nil && connectionOf(picked) == *connection {
		return nil, true
	}
	choice, err := photoChoiceOf(value)
	if err != nil || len(choice.AlbumIDs) == 0 {
		return value, false
	}
	kept := slices.DeleteFunc(slices.Clone(choice.AlbumIDs), func(id uint) bool { return slices.Contains(albums, id) })
	switch len(kept) {
	case len(choice.AlbumIDs):
		return value, false
	case 0:
		return nil, true // Not all photos in their place
	}
	choice.AlbumIDs = kept
	return choice.setting(), true
}

// forgetOnPages takes a connection and albums that are deleted out of what
// frames only remember of pages.
func forgetOnPages(tx *gorm.DB, connection *uint, albums []uint) error {
	var setups []model.PageSetup
	if err := tx.Find(&setups).Error; err != nil {
		return err
	}
	for _, setup := range setups {
		changed := false
		for _, spot := range setup.Spots {
			for key, value := range spot.Settings {
				left, other := without(value, connection, albums)
				if left == nil && other {
					delete(spot.Settings, key)
				} else if other {
					spot.Settings[key] = left
				}
				changed = changed || other
			}
		}
		if !changed {
			continue
		}
		if err := tx.Model(&model.PageSetup{}).
			Where("device_id = ? AND schedule_id = ? AND page_id = ?", setup.DeviceID, setup.ScheduleID, setup.PageID).
			Select("spots").Updates(&setup).Error; err != nil {
			return err
		}
	}
	return nil
}
