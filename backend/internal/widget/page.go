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
	// LayoutDashboard is a heading and cards in two columns, without a photo
	LayoutDashboard = "dashboard"
)

// The zones widgets go in, in every layout.
const (
	ZoneStart = "start" // the heading: left, or on top
	ZoneEnd   = "end"   // the heading's right; not in a side panel
	ZoneBody  = "body"  // below the heading; not in an overlay
	ZoneCards = "cards" // on a dashboard only
)

// The spaces a card can take: one by default, or two or four of them.
const (
	CardWide  = "wide"
	CardTall  = "tall"
	CardLarge = "large"
)

// layoutZones are a layout's zones, in the order they are laid out.
var layoutZones = map[string][]string{
	LayoutStrip:   {ZoneStart, ZoneEnd, ZoneBody},
	LayoutOverlay: {ZoneStart, ZoneEnd},
	LayoutPanel:   {ZoneStart, ZoneBody},

	LayoutDashboard: {ZoneStart, ZoneEnd, ZoneCards},
}

// SizeOf is the shape of the space in a zone.
func SizeOf(layout, zone string) string {
	switch {
	case layout == LayoutOverlay:
		return SizeOverlay
	case layout == LayoutPanel:
		return SizePanel
	case zone == ZoneCards:
		return SizeCard
	default:
		return SizeStrip
	}
}

// Layout is a layout and what its zones take.
type Layout struct {
	ID    string            `json:"id"`
	Photo bool              `json:"photo"`
	Zones []string          `json:"zones"`
	Sizes map[string]string `json:"sizes"` // by zone
}

// Layouts are all layouts, in the order to offer them.
func Layouts() []Layout {
	var out []Layout
	for _, id := range []string{LayoutDashboard, LayoutPanel, LayoutStrip, LayoutOverlay} {
		one := Layout{ID: id, Photo: HasPhoto(id), Zones: layoutZones[id], Sizes: map[string]string{}}
		for _, zone := range one.Zones {
			one.Sizes[zone] = SizeOf(id, zone)
		}
		out = append(out, one)
	}
	return out
}

// MaxItems bounds the browser pages a picture takes.
const MaxItems = 12

// HasPhoto reports whether a layout shows a photo.
func HasPhoto(layout string) bool { return layout != LayoutDashboard }

// Page is what a frame shows next to its photo, or in place of one.
type Page struct {
	Layout string
	Items  []Item // in a zone, in this order
}

// Item is a widget on a page.
type Item struct {
	Zone     string
	Card     string // The space it takes in ZoneCards, "" for one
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
	Inks          Inks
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
	// Sources fetch the data from outside: "weather", "calendar" and those of
	// Home Assistant
	Sources map[string]Source
}

func (s *Scene) portrait() bool { return s.Height > s.Width }

// small: a panel with room for little text
func (s *Scene) small() bool { return s.Width*s.Height < 500000 }

// Inks are the colors a panel has besides black and white.
type Inks int

const (
	InksSix  Inks = iota // red, yellow, blue and green
	InksFour             // red and yellow
	InksGray             // shades of gray, at least by dithering
	InksAny              // the frame finds the nearest to any color itself
)

// colors are the CSS variables for a panel's inks. A color it doesn't have is
// one that can still be told from the paper.
func (i Inks) colors() [][2]string {
	red, yellow, blue, green := "#f00", "#ff0", "#00f", "#0f0"
	switch i {
	case InksFour:
		blue, green = "#000", "#000"
	case InksGray:
		red, yellow, blue, green = "#000", "#aaa", "#000", "#000"
	}
	return [][2]string{{"red", red}, {"yellow", yellow}, {"blue", blue}, {"green", green}}
}

// variables are the CSS variables a widget can use.
func (s *Scene) variables() [][2]string {
	// The converter does the same to a page with a photo as a whole, and so
	// does a frame that finds the colors itself
	brightness := "1"
	if !HasPhoto(s.Layout) && s.Inks != InksAny {
		brightness = "0.78"
	}
	return append(append(s.textSizes(), s.Inks.colors()...), [2]string{"photo-brightness", brightness})
}

// Check tells what is wrong with the page.
func (p *Page) Check() error {
	zones, ok := layoutZones[p.Layout]
	if !ok {
		return fmt.Errorf("unknown layout %q", p.Layout)
	}
	if len(p.Items) > MaxItems {
		return fmt.Errorf("more than %d widgets on a page", MaxItems)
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
		switch item.Card {
		case "":
		case CardWide, CardTall, CardLarge:
			if item.Zone != ZoneCards {
				return fmt.Errorf("only a card can be %s", item.Card)
			}
		default:
			return fmt.Errorf("unknown card size %q", item.Card)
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
		// The one number a widget is about
		{name: "value-size", over: 9, small: 7.5, large: 8.4},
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
