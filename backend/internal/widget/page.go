package widget

import (
	"fmt"
	"image"
	"math"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/faces"
)

// The page layouts.
const (
	LayoutStrip   = "photo_info"    // a photo and an info strip
	LayoutOverlay = "photo_overlay" // widgets over the bottom of a photo
	LayoutPanel   = "side_panel"    // a photo and a side panel
)

// The zones widgets go in, in every layout.
const (
	ZoneStart = "start" // the heading: left, or on top
	ZoneEnd   = "end"   // the heading's right; not in a side panel
	ZoneBody  = "body"  // below the heading; not in an overlay
)

// layoutZones are a layout's zones, in the order they are laid out.
var layoutZones = map[string][]string{
	LayoutStrip:   {ZoneStart, ZoneEnd, ZoneBody},
	LayoutOverlay: {ZoneStart, ZoneEnd},
	LayoutPanel:   {ZoneStart, ZoneBody},
}

var layoutSizes = map[string]string{
	LayoutStrip: SizeStrip, LayoutOverlay: SizeOverlay, LayoutPanel: SizePanel,
}

// maxItems bounds the browser pages a picture takes.
const maxItems = 12

// Page is what a frame shows next to its photo.
type Page struct {
	Layout string
	Items  []Item // in a zone, in this order
}

// Item is a widget on a page.
type Item struct {
	Zone     string
	Widget   *Widget
	Settings map[string]any
	// Sample: with its own made-up data in place of the scene's
	Sample bool
	// NoData: as if none of its data could be fetched
	NoData bool
}

// Scene is a page and what is drawn with it.
type Scene struct {
	Page
	Width, Height int
	Photo         image.Image
	DisplayMode   string // "cover" (the default) or "fit"
	// Bars is the color around a photo shown whole, in place of its blurred copy
	Bars string
	// Now is the time to show, in the frame's time zone
	Now time.Time
	// Taken is when the photo was taken, nil if not known. TakenLocal: it is a
	// local wall-clock time, shown without conversion.
	Taken      *time.Time
	TakenLocal bool
	// Sources fetch the data from outside: "weather" and "calendar"
	Sources map[string]Source
}

func (s *Scene) portrait() bool { return s.Height > s.Width }

// small: a panel with room for little text
func (s *Scene) small() bool { return s.Width*s.Height < 500000 }

func (p *Page) check() error {
	zones, ok := layoutZones[p.Layout]
	if !ok {
		return fmt.Errorf("unknown layout %q", p.Layout)
	}
	if len(p.Items) > maxItems {
		return fmt.Errorf("more than %d widgets on a page", maxItems)
	}
	for _, item := range p.Items {
		if item.Widget == nil {
			return fmt.Errorf("a widget on the page is missing")
		}
		found := false
		for _, zone := range zones {
			found = found || zone == item.Zone
		}
		if !found {
			return fmt.Errorf("layout %s has no zone %q", p.Layout, item.Zone)
		}
	}
	return nil
}

// textSizes are the CSS variables for text, icons and spacing, in px. They
// grow with the panel, but less than it does: 4.8 at 800×480, 8.5 at 1200×1600.
func (s *Scene) textSizes() [][2]string {
	unit := 4.8 * math.Pow(float64(min(s.Width, s.Height))/480, 0.62)
	sizes := []struct {
		name               string
		over, small, large float64
	}{
		{name: "body-size", over: 4.7, small: 3.5, large: 3.1},
		{name: "secondary-size", over: 4.0, small: 3.0, large: 2.6},
		{name: "heading-size", over: 6.8, small: 4.5, large: 4.4},
		{name: "icon-size", over: 13.5, small: 9.0, large: 8.8},
		{name: "small-icon-size", over: 8.3, small: 6.0, large: 5.5},
		{name: "padding", over: 3.6, small: 2.4, large: 3.1},
		{name: "gap", over: 2.6, small: 1.6, large: 2.1},
	}
	out := make([][2]string, 0, len(sizes))
	for _, size := range sizes {
		times := size.large
		if s.Layout == LayoutOverlay {
			times = size.over
		} else if s.small() {
			times = size.small
		}
		out = append(out, [2]string{size.name, fmt.Sprintf("%.0fpx", math.Round(unit*times))})
	}
	return out
}

// photoShare is how much of the panel the photo gets at least, along the side
// it shares with the widgets.
func photoShare(layout string, portrait bool) float64 {
	switch {
	case layout == LayoutOverlay:
		return 1
	case portrait || layout == LayoutPanel:
		return 0.80
	default:
		return 0.75
	}
}

// photoPosition is where a layout crops the photo, for CSS: with its faces in
// view, else around the center.
func (s *Scene) photoPosition() string {
	x, y := 0.5, 0.5
	if s.DisplayMode != "fit" && s.Photo != nil && !s.Photo.Bounds().Empty() {
		// The info strip is as large as its text, up to a limit. What is seen
		// next to the largest one is seen next to any other.
		w, h := s.Width, s.Height
		smallW, smallH := w, h
		share := photoShare(s.Layout, s.portrait())
		if s.portrait() {
			smallH = int(float64(h) * share)
		} else {
			smallW = int(float64(w) * share)
		}
		if s.Layout == LayoutPanel { // Its panel has one size
			w, h = smallW, smallH
		}
		found, size := faces.Detect(s.Photo), s.Photo.Bounds()
		x, _ = faces.CropFor(found, size.Dx(), size.Dy(), smallW, h)
		_, y = faces.CropFor(found, size.Dx(), size.Dy(), w, smallH)
	}
	return fmt.Sprintf("%.2f%% %.2f%%", x*100, y*100)
}
