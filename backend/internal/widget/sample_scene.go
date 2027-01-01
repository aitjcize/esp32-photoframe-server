package widget

import "time"

// samplePlaces are where a widget of each size is drawn alone.
var samplePlaces = map[string]struct{ layout, zone string }{
	SizeStrip:   {LayoutStrip, ZoneBody},
	SizeOverlay: {LayoutOverlay, ZoneStart},
	SizePanel:   {LayoutPanel, ZoneBody},
	SizeCard:    {LayoutDashboard, ZoneCards},
}

// sampleCards are the shapes a card is drawn in, on one dashboard.
var sampleCards = []string{"", "", CardWide, CardShort, CardShort}

// SampleScene shows a widget alone in one of its sizes, with its sample data or
// as if there was none.
func SampleScene(w *Widget, size string, width, height int, inks Inks, noData bool) Scene {
	at, shapes := samplePlaces[size], []string{""}
	if size == SizeCard {
		shapes = sampleCards
		if w.ID == Photo {
			shapes = shapes[:MaxPhotos] // As many as a page can have
		}
	}
	var items []Item
	for _, card := range shapes {
		items = append(items, Item{Zone: at.zone, Card: card, Widget: w, Sample: !noData, NoData: noData})
	}
	// Always the same, so that pictures can be compared
	now, err := time.Parse(SampleTime, w.Sample.Now)
	if err != nil {
		now = time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC)
	}
	return Scene{
		Page:  Page{Layout: at.layout, Items: items},
		Width: width, Height: height, Photo: SamplePhoto(), Inks: inks,
		Now: now,
	}
}
