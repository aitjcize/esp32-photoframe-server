package widget

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/faces"
)

// The page layouts.
const (
	LayoutStrip   = "photo_info"    // a photo and an info strip
	LayoutOverlay = "photo_overlay" // widgets over the bottom of a photo
	LayoutPanel   = "side_panel"    // a photo and a side panel
	// LayoutDashboard is a heading and cards
	LayoutDashboard = "dashboard"
)

// The zones widgets go in, in every layout.
const (
	ZoneStart = "start" // the heading: left, or on top
	ZoneEnd   = "end"   // the heading's right; not in a side panel
	ZoneBody  = "body"  // below the heading; not in an overlay
	ZoneCards = "cards" // on a dashboard only
	ZonePhoto = "photo" // the photo, one: not on a dashboard
)

// The spaces a card can take: one by default, or half of one, two or four.
const (
	CardShort = "short"
	CardWide  = "wide"
	CardTall  = "tall"
	CardLarge = "large"
)

// layoutZones are a layout's zones, in the order they are laid out.
var layoutZones = map[string][]string{
	LayoutStrip:   {ZonePhoto, ZoneStart, ZoneEnd, ZoneBody},
	LayoutOverlay: {ZonePhoto, ZoneStart, ZoneEnd},
	LayoutPanel:   {ZonePhoto, ZoneStart, ZoneBody},

	LayoutDashboard: {ZoneStart, ZoneEnd, ZoneCards},
	// Named for the form a widget has there
	LayoutHTML: {ZoneCards, SizeStrip, SizePanel, SizeOverlay},
}

// Turned is the page for a frame that hangs the other way: the panel is beside
// the photo on a lying one, and below it on an upright one, unless one of its
// widgets isn't made for that.
func (p Page) Turned(width, height int) Page {
	as := p
	from, to := ZoneEnd, ZoneStart
	switch {
	case p.Layout == LayoutPanel && height > width:
		p.Layout, from, to = LayoutStrip, ZoneStart, ZoneEnd
	case p.Layout == LayoutStrip && width > height:
		p.Layout = LayoutPanel
	default:
		return p
	}
	p.Items = slices.Clone(p.Items)
	for i := range p.Items {
		// The weather is what the strip has at its right
		if item := &p.Items[i]; item.Zone == from && (to == ZoneStart || item.Widget.ID == Weather) {
			item.Zone = to
		}
		if item := p.Items[i]; !slices.Contains(item.Widget.Sizes, SizeOf(p.Layout, item.Zone)) {
			return as
		}
	}
	return p
}

// SizeOf is the shape of the space in a zone.
func SizeOf(layout, zone string) string {
	switch {
	case zone == ZonePhoto:
		return SizePhoto
	case layout == LayoutOverlay:
		return SizeOverlay
	case layout == LayoutPanel:
		return SizePanel
	case zone == ZoneCards:
		return SizeCard
	case layout == LayoutHTML:
		return zone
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
	for _, id := range []string{LayoutDashboard, LayoutPanel, LayoutStrip, LayoutOverlay, LayoutHTML} {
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

// MaxPhotos bounds the photos on a page: each is fetched and converted.
const MaxPhotos = 4

// HasPhoto reports whether a layout shows a photo.
func HasPhoto(layout string) bool { return layout != LayoutDashboard && layout != LayoutHTML }

// Page is what a frame shows: widgets, which can be next to a photo.
type Page struct {
	Layout string
	Items  []Item // in a zone, in this order
	// HTML is what LayoutHTML is laid out with. Vacant are its places without a
	// widget yet, with their names: a preview shows them.
	HTML   string
	Vacant map[string]string
}

// Item is a widget on a page.
type Item struct {
	ID       string // Its place in HTML
	Zone     string
	Card     string  // The space it takes in ZoneCards, "" for one
	Color    string  // Of its card, "" for the widget's own
	Text     string  // The color of its text, "" for one that can be read there
	Accent   string  // And of what stands out, as its manifest names it
	Scale    float64 // Of its text, icons and spacing, 0 for 1
	Widget   *Widget
	Settings map[string]any
	// Data is what its widget gets of its data, when it is there already
	Data map[string]any
	// Taken is when the photo of this item was, as in Scene
	Taken      *time.Time
	TakenLocal bool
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
	// SendPhoto: with the photo in it, also in a preview
	SendPhoto bool
	// Preview: for a screen, and drawn again and again with small changes
	Preview bool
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

	jpeg string // The photo in base64, as sent
}

func (s *Scene) portrait() bool { return s.Height > s.Width }

// small: a panel with room for little text
func (s *Scene) small() bool { return s.Width*s.Height < 500000 }

// Inks are the colors a panel has besides black and white.
type Inks int

const (
	InksSix  Inks = iota // red, yellow, blue and green
	InksFour             // red and yellow
	InksGray             // shades of gray
	InksTwo              // none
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
	case InksTwo:
		red, yellow, blue, green = "#000", "#000", "#000", "#000"
	}
	return [][2]string{{"red", red}, {"yellow", yellow}, {"blue", blue}, {"green", green}}
}

// flatBrightness is how bright a panel's paper is: what isn't drawn in one of
// its inks is made as much darker, or it would be washed out.
const flatBrightness = 0.78

func (s *Scene) darkens() bool { return !HasPhoto(s.Layout) && s.Inks != InksAny && !s.Preview }

// variables are the CSS variables an item's widget can use.
func (s *Scene) variables(item Item) [][2]string {
	overlay := s.Layout == LayoutOverlay || item.Zone == SizeOverlay
	// The converter does the same to a page with a photo as a whole, and so
	// does a frame that finds the colors itself
	brightness := "1"
	if s.darkens() {
		brightness = fmt.Sprint(flatBrightness)
	}
	paper, ink, accent := s.itemColors(item)
	colors := s.Inks.colors()
	if item.Zone == ZoneCards && s.colorOf(item) != White {
		// On a colored card only one is sure to be seen
		for i := range colors {
			colors[i][1] = ink
		}
	}
	picked := item.Zone == ZoneCards && s.picked(item, item.Accent, paper) != ""
	for i := range colors {
		if picked {
			colors[i][1] = accent
		} else if item.Zone == ZoneCards && colors[i][1] == "#000" {
			colors[i][1] = ink // One the panel lacks is as its text
		}
	}
	onAccent, plain := paper, item
	plain.Text, plain.Accent = "", ""
	if _, _, own := s.itemColors(plain); accent != own {
		onAccent = readableOn(accent)
	}
	for i := range colors {
		colors[i][1] = s.seen(colors[i][1])
	}
	scale := item.Scale
	if scale == 0 {
		scale = 1
	}
	return append(append(s.textSizes(overlay, scale), colors...), [][2]string{
		{"paper", s.seen(paper)}, {"ink", s.seen(ink)}, {"accent", s.seen(accent)}, {"on-accent", s.seen(onAccent)}, {"photo-brightness", brightness},
	}...)
}

// onPanel is about what a panel's inks look like, as the clients' color
// pickers show them too: far from the pure colors that stand for them.
var onPanel = map[string]string{
	"#000": "#222222", "#f00": "#b3261e", "#ff0": "#f2c318", "#00f": "#2a5db0", "#0f0": "#3d7a4a",
}

// seen is a color as CSS: in a preview as it will look.
func (s *Scene) seen(color string) string {
	if look := onPanel[color]; s.Preview && look != "" {
		return look
	}
	return color
}

// The colors a card can have, besides any other as #rrggbb.
const (
	White  = "white"
	Black  = "black"
	Red    = "red"
	Yellow = "yellow"
	Blue   = "blue"
	Green  = "green"
	// Orange is none of a panel's own: it is mixed like any other color
	Orange = "orange"
)

const orange = "#e8954a"

// Colors are the known ones.
var Colors = []string{White, Black, Red, Orange, Yellow, Blue, Green}

// pure are those by what is drawn for them
var pure = map[string]string{
	"#ffffff": White, "#000000": Black, "#ff0000": Red, "#ffff00": Yellow, "#0000ff": Blue, "#00ff00": Green,
}

// How much smaller and larger a page can make a widget's text
const minScale, maxScale = 0.5, 4.0

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func isColor(color string) bool { return slices.Contains(Colors, color) || hexColor.MatchString(color) }

// color is what an item's card has.
func (i *Item) color() string {
	if named := pure[i.Color]; named != "" {
		return named
	}
	if i.Color != "" {
		return i.Color
	}
	if i.Widget.Color != "" {
		return i.Widget.Color
	}
	return White
}

// colorOf is what the card of an item has: the page's own where that is HTML
// and says nothing of it.
func (s *Scene) colorOf(item Item) string {
	if s.Layout == LayoutHTML && item.Color == "" {
		return White
	}
	return item.color()
}

// itemColors are what an item is drawn on, with, and what stands out there.
func (s *Scene) itemColors(item Item) (paper, ink, accent string) {
	switch {
	case item.Zone == ZoneCards:
		color := s.colorOf(item)
		if color == Orange {
			color = orange
		}
		if hexColor.MatchString(color) {
			paper, ink, accent = s.mixed(color)
		} else {
			paper, ink, accent = s.Inks.card(color)
		}
		text := cmp.Or(s.picked(item, item.Text, paper), ink)
		if accent == ink {
			accent = text
		}
		return paper, text, cmp.Or(s.picked(item, item.Accent, paper), accent)
	case s.Layout == LayoutOverlay, item.Zone == SizeOverlay:
		return "#000", "#fff", "#fff"
	}
	return s.Inks.card(White)
}

// card are the colors of a card as CSS: the paper, what is written on it, and
// what stands out there. A color the panel lacks is one it can show.
func (i Inks) card(color string) (paper, ink, accent string) {
	for _, one := range i.colors() {
		if one[0] == color {
			paper = one[1]
		}
	}
	blue := i.colors()[2][1]
	switch {
	case color == Black, paper == "#000":
		return "#000", "#fff", "#fff"
	case color == Yellow && i == InksGray:
		return "#fff", "#000", blue // Text is hard to read on dots
	case color == Yellow:
		return paper, "#000", "#000"
	case paper == "":
		return "#fff", "#000", blue
	}
	return paper, "#fff", "#fff"
}

// picked is the pen for a color picked for what is on a card, "" if it wouldn't
// be seen there, as where a panel lacks it. What is behind a card without a
// color is the page's business.
func (s *Scene) picked(item Item, color, paper string) string {
	pen := s.pen(color)
	if clear := s.Layout == LayoutHTML && item.Color == ""; pen == paper && !clear {
		return ""
	}
	return pen
}

// readableOn is black or white, for what is drawn on a color given as CSS.
func readableOn(color string) string {
	switch color {
	case "#fff", "#ff0", "#aaa":
		return "#000"
	case "#000", "#f00", "#00f", "#0f0":
		return "#fff"
	}
	if isDark(color) {
		return "#fff"
	}
	return "#000"
}

// pen is a color to write and draw with as CSS, "" for none.
func (s *Scene) pen(color string) string {
	if named := pure[color]; named != "" {
		color = named
	}
	switch color {
	case "":
		return ""
	case White:
		return "#fff"
	case Black:
		return "#000"
	case Orange:
		color = orange
	}
	for _, one := range s.Inks.colors() {
		if one[0] == color {
			return one[1]
		}
	}
	if s.Inks == InksGray || s.Inks == InksTwo {
		if isDark(color) {
			return "#000"
		}
		return "#fff"
	}
	return s.shade(color)
}

// isDark reports whether white is easier to read on #rrggbb than black.
func isDark(color string) bool {
	var rgb [3]uint8
	_, _ = fmt.Sscanf(color, "#%02x%02x%02x", &rgb[0], &rgb[1], &rgb[2])
	light := 0.0
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		light += weight * math.Pow(float64(rgb[i])/255, 2.2)
	}
	return light < 0.18
}

// mixed are the same for a card of any color, which a panel makes of dots.
func (s *Scene) mixed(color string) (paper, ink, accent string) {
	dark := isDark(color)
	if s.Inks == InksGray || s.Inks == InksTwo {
		// Text is hard to read on their few shades
		if dark {
			return s.Inks.card(Black)
		}
		return s.Inks.card(White)
	}
	paper = s.shade(color)
	if dark {
		return paper, "#fff", "#fff"
	}
	return paper, "#000", "#000"
}

// shade is a color that isn't one of the inks, #rrggbb, as it is drawn.
func (s *Scene) shade(color string) string {
	if !s.darkens() {
		return color
	}
	var rgb [3]uint8
	_, _ = fmt.Sscanf(color, "#%02x%02x%02x", &rgb[0], &rgb[1], &rgb[2])
	for i := range rgb {
		rgb[i] = uint8(math.Round(float64(rgb[i]) * flatBrightness))
	}
	return fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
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
	photos, main := 0, 0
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
		if item.Widget.ID == Photo {
			if photos++; photos > MaxPhotos {
				return fmt.Errorf("more than %d photos on a page", MaxPhotos)
			}
		}
		if item.Zone == ZonePhoto {
			if main++; main > 1 {
				return fmt.Errorf("a page has one photo to put widgets on")
			}
		}
		for _, color := range []string{item.Color, item.Text, item.Accent} {
			if color != "" && (item.Zone != ZoneCards || !isColor(color)) {
				return fmt.Errorf("only a card can have a color, one of %s or #rrggbb", strings.Join(Colors, ", "))
			}
		}
		if item.Scale != 0 && (p.Layout != LayoutHTML || item.Scale < minScale || item.Scale > maxScale) {
			return fmt.Errorf("the scale of a widget in HTML is from %g to %g", minScale, maxScale)
		}
		switch item.Card {
		case "":
		case CardShort, CardWide, CardTall, CardLarge:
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
// scale makes them larger.
func (s *Scene) textSizes(overlay bool, scale float64) [][2]string {
	unit := scale * 4.8 * math.Pow(float64(min(s.Width, s.Height))/480, 0.62)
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
		{name: "gap", over: 2.6, small: 1.8, large: 2.4},
		{name: "radius", over: 3, small: 2.4, large: 3.4}, // Of a card's corners
		// The one number a widget is about
		{name: "value-size", over: 9, small: 7.5, large: 8.4},
	}
	out := make([][2]string, 0, len(sizes))
	for _, size := range sizes {
		times := size.large
		if overlay {
			times = size.over
		} else if s.small() {
			times = size.small
		}
		out = append(out, [2]string{size.name, fmt.Sprintf("%.0fpx", math.Round(unit*times))})
	}
	return out
}

// overlaySizes are for the space around text over a photo, which is larger.
func (s *Scene) overlaySizes() (out [][2]string) {
	for _, size := range s.textSizes(true, 1) {
		if size[0] == "padding" || size[0] == "gap" {
			out = append(out, [2]string{"overlay-" + size[0], size[1]})
		}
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
