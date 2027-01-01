package service

import (
	"slices"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// PagesWith are the names of the pages each widget is on, by its ID: as the
// page has it, or in a placeholder of a frame.
func PagesWith(db *gorm.DB) (map[string][]string, error) {
	pages, err := Pages(db)
	if err != nil {
		return nil, err
	}
	var setups []model.PageSetup
	if err := db.Find(&setups).Error; err != nil {
		return nil, err
	}
	on := map[string][]string{}
	for _, page := range pages {
		add := func(id string) {
			if id != "" && !slices.Contains(on[id], page.Name) {
				on[id] = append(on[id], page.Name)
			}
		}
		for _, item := range page.Items {
			add(item.Widget)
		}
		for _, setup := range setups {
			if setup.PageID != page.ID {
				continue
			}
			for _, item := range page.Items {
				add(setup.Spots[item.ID].Widget)
			}
		}
	}
	delete(on, model.NoWidget)
	return on, nil
}
