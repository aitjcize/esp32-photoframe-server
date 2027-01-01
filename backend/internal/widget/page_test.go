package widget

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTextSizesGrowWithThePanel(t *testing.T) {
	size := func(layout string, w, h int, name string) string {
		s := Scene{Page: Page{Layout: layout}, Width: w, Height: h}
		for _, one := range s.textSizes(s.Layout == LayoutOverlay, 1) {
			if one[0] == name {
				return one[1]
			}
		}
		return ""
	}
	// What the overlay had before there were widgets
	assert.Equal(t, "33px", size(LayoutOverlay, 800, 480, "heading-size"))
	assert.Equal(t, "22px", size(LayoutStrip, 480, 800, "heading-size"))
	assert.Equal(t, "37px", size(LayoutPanel, 1600, 1200, "heading-size"))
	assert.Equal(t, "58px", size(LayoutOverlay, 1200, 1600, "heading-size"))
}

func TestPageCheck(t *testing.T) {
	date := Item{Zone: ZoneStart, Widget: Find(Date)}
	assert.NoError(t, (&Page{Layout: LayoutPanel, Items: []Item{date}}).Check())
	assert.ErrorContains(t, (&Page{Layout: "grid"}).Check(), "unknown layout")
	assert.ErrorContains(t, (&Page{Layout: LayoutPanel, Items: []Item{{Zone: ZoneStart}}}).Check(), "missing")
	date.Zone = ZoneBody
	assert.ErrorContains(t, (&Page{Layout: LayoutOverlay, Items: []Item{date}}).Check(), "no zone")
	date.Zone, date.Card = ZoneCards, CardWide
	assert.NoError(t, (&Page{Layout: LayoutDashboard, Items: []Item{date}}).Check())
	date.Card = "huge"
	assert.ErrorContains(t, (&Page{Layout: LayoutDashboard, Items: []Item{date}}).Check(), "card size")
	date.Zone, date.Card = ZoneStart, CardWide
	assert.ErrorContains(t, (&Page{Layout: LayoutDashboard, Items: []Item{date}}).Check(), "only a card")
	date.Card, date.Color = "", Red
	assert.ErrorContains(t, (&Page{Layout: LayoutPanel, Items: []Item{date}}).Check(), "can have a color")
	date.Zone = ZoneCards
	assert.NoError(t, (&Page{Layout: LayoutDashboard, Items: []Item{date}}).Check())
	date.Color = "pink"
	assert.ErrorContains(t, (&Page{Layout: LayoutDashboard, Items: []Item{date}}).Check(), "can have a color")
	date.Color = ""
	photo := Item{Zone: ZonePhoto, Widget: Find(Photo)}
	assert.NoError(t, (&Page{Layout: LayoutPanel, Items: []Item{photo}}).Check())
	assert.ErrorContains(t, (&Page{Layout: LayoutPanel, Items: []Item{photo, photo}}).Check(), "one photo")
	photo.Zone = ZoneCards
	assert.ErrorContains(t, (&Page{Layout: LayoutDashboard, Items: []Item{photo, photo, photo, photo, photo}}).Check(), "4 photos")
	assert.ErrorContains(t, (&Page{Layout: LayoutPanel, Items: make([]Item, MaxItems+1)}).Check(), "more than")
}

func fetch(t *testing.T, s *Scene, id string, settings map[string]any) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	return s.data(ctx, Item{Widget: Find(id), Settings: settings})
}

func TestDates(t *testing.T) {
	taipei, err := time.LoadLocation("Asia/Taipei")
	require.NoError(t, err)
	now := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC).In(taipei)
	taken := time.Date(2019, 7, 4, 23, 30, 0, 0, time.UTC)
	today := func(format string) any {
		return fetch(t, &Scene{Now: now}, Date, map[string]any{"format": format})["today"].(map[string]string)["text"]
	}
	assert.Equal(t, "Fri, Jan 01", today(""), "the default")
	assert.Equal(t, "2027-01-01", today("2006-01-02"))
	photo := func(s Scene, format string) any {
		s.Now = now
		return fetch(t, &s, PhotoDate, map[string]any{"format": format})["photo"].(map[string]string)["taken"]
	}
	assert.Equal(t, "", photo(Scene{}, ""))
	assert.Equal(t, "Jul 05, 2019", photo(Scene{Taken: &taken}, ""), "the default has the year")
	assert.Equal(t, "2019-07-05", photo(Scene{Taken: &taken}, "2006-01-02"))
	assert.Equal(t, "2019-07-04", photo(Scene{Taken: &taken, TakenLocal: true}, "2006-01-02"), "its own day everywhere")
}

// A local wall-clock date shows its own day in every time zone; an instant is
// converted to the frame's.
func TestPhotoDateInEveryZone(t *testing.T) {
	for zone, want := range map[string]string{
		"America/New_York": "2024-03-05", "Pacific/Auckland": "2024-03-06",
		"Pacific/Kiritimati": "2024-03-06", "Pacific/Pago_Pago": "2024-03-05", "UTC": "2024-03-05",
	} {
		at, err := time.LoadLocation(zone)
		require.NoError(t, err)
		taken := time.Date(2024, 3, 5, 23, 30, 0, 0, time.UTC)
		s := Scene{Now: time.Now().In(at), Taken: &taken}
		format := map[string]any{"format": "2006-01-02"}
		assert.Equal(t, map[string]string{"taken": want}, fetch(t, &s, PhotoDate, format)["photo"], zone)
		for _, local := range []time.Time{
			time.Date(2024, 3, 5, 0, 0, 0, 0, time.UTC), taken, time.Date(1965, 7, 1, 0, 0, 0, 0, time.UTC),
		} {
			s := Scene{Now: time.Now().In(at), Taken: &local, TakenLocal: true}
			assert.Equal(t, map[string]string{"taken": local.Format("2006-01-02")}, fetch(t, &s, PhotoDate, format)["photo"], zone)
		}
	}
}

func TestDataFromOutside(t *testing.T) {
	var asked map[string]any
	place := map[string]any{"lat": 25.0, "lon": 121.0}
	s := &Scene{Sources: map[string]Source{"weather": func(_ context.Context, args map[string]any, _ time.Time) (any, error) {
		asked = args
		return "sunny", nil
	}}}
	assert.Equal(t, map[string]any{"now": "sunny"}, fetch(t, s, Weather, map[string]any{"place": place}))
	assert.Equal(t, map[string]any{"place": place}, asked, "the setting's value")

	// The widget learns that there is none, not why
	s.Sources["weather"] = func(context.Context, map[string]any, time.Time) (any, error) {
		return nil, errors.New("http://user:secret@somewhere")
	}
	assert.Equal(t, map[string]any{"now": failed}, fetch(t, s, Weather, nil))
	assert.Equal(t, map[string]any{"now": failed}, fetch(t, &Scene{}, Weather, nil), "no such source here")
	stuck := make(chan struct{})
	defer close(stuck)
	s.Sources["weather"] = func(context.Context, map[string]any, time.Time) (any, error) { <-stuck; return nil, nil }
	assert.Equal(t, map[string]any{"now": failed}, fetch(t, s, Weather, nil), "one that never answers")
}

func TestSettingDefaults(t *testing.T) {
	m, err := ParseManifest([]byte(goodManifest))
	require.NoError(t, err)
	item := Item{Widget: &Widget{Manifest: m}, Settings: map[string]any{"tone": "dark", "gone": 1}}
	assert.Equal(t, map[string]any{"tone": "dark", "format": "15:04"}, item.values())
}

func TestFontPathsTryTheOverrideFirst(t *testing.T) {
	docker := "/usr/share/fonts/material/MaterialSymbolsOutlined.ttf"
	assert.Equal(t, docker, fontPaths("")[0])
	assert.Equal(t, []string{"/dev/fonts/icons.ttf", docker}, fontPaths("/dev/fonts/icons.ttf")[:2])
}

// #71: make dev keeps the font outside the Docker paths
func TestLoadFontReadsTheFirstThatExists(t *testing.T) {
	dir := t.TempDir()
	font := filepath.Join(dir, "MaterialSymbolsOutlined.ttf")
	require.NoError(t, os.WriteFile(font, []byte("font bytes"), 0o644))
	missing := filepath.Join(dir, "missing.ttf")
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("font bytes")), loadFont([]string{missing, font}))
	assert.Empty(t, loadFont([]string{missing}))
}

// Chrome gets none of the server's secrets.
func TestEnvironment(t *testing.T) {
	assert.Equal(t, []string{"PATH=/bin", "LC_ALL=C", "HOME=/root"}, environment([]string{
		"SUPERVISOR_TOKEN=secret", "PATH=/bin", "LC_ALL=C", "JWT_SECRET=secret", "HOME=/root", "DB_PATH=/data/x"}))
}

// Every zone of every layout can be filled with something.
func TestLayoutsHaveWidgets(t *testing.T) {
	for _, layout := range Layouts() {
		for _, zone := range layout.Zones {
			fits := 0
			for _, w := range All() {
				for _, size := range w.Sizes {
					if size == layout.Sizes[zone] {
						fits++
					}
				}
			}
			assert.Equal(t, zone == ZonePhoto, fits == 1, "%s %s", layout.ID, zone)
			assert.Positive(t, fits, "%s %s", layout.ID, zone)
		}
	}
	assert.Len(t, Layouts(), len(layoutZones))
}

func TestColorsAreThoseOfThePanel(t *testing.T) {
	variable := func(layout string, inks Inks, name string) string {
		for _, one := range (&Scene{Page: Page{Layout: layout}, Inks: inks, Width: 800, Height: 480}).variables(Item{Widget: Find(HAValue)}) {
			if one[0] == name {
				return one[1]
			}
		}
		return ""
	}
	assert.Equal(t, "#00f", variable(LayoutDashboard, InksSix, "blue"))
	assert.Equal(t, "#000", variable(LayoutDashboard, InksFour, "blue"), "it has none")
	assert.Equal(t, "#f00", variable(LayoutDashboard, InksFour, "red"))
	assert.Equal(t, "#000", variable(LayoutDashboard, InksGray, "red"))
	// Photos are darkened once: here, by the converter or by the frame
	assert.Equal(t, "0.78", variable(LayoutDashboard, InksSix, "photo-brightness"))
	assert.Equal(t, "1", variable(LayoutPanel, InksSix, "photo-brightness"))
	assert.Equal(t, "1", variable(LayoutDashboard, InksAny, "photo-brightness"))
}

// The pure colors stand for the inks, which are far from as bright.
func TestPreviewHasThePanelsColors(t *testing.T) {
	paper := func(inks Inks, color string, preview bool) string {
		s := Scene{Page: Page{Layout: LayoutDashboard}, Inks: inks, Width: 800, Height: 480, Preview: preview}
		for _, one := range s.variables(Item{Zone: ZoneCards, Widget: Find(Date), Color: color}) {
			if one[0] == "paper" {
				return one[1]
			}
		}
		return ""
	}
	assert.Equal(t, "#3d7a4a", paper(InksSix, Green, true))
	assert.Equal(t, "#0f0", paper(InksSix, Green, false), "the panel's ink")
	assert.Equal(t, "#222222", paper(InksGray, Green, true), "as black as that gets")
	assert.Equal(t, "#fff", paper(InksSix, White, true))
	assert.Equal(t, "#123456", paper(InksSix, "#123456", true))
}

func TestCardColors(t *testing.T) {
	colors := func(inks Inks, item Item) []string {
		item.Zone = ZoneCards
		s := Scene{Page: Page{Layout: LayoutDashboard}, Inks: inks, Width: 800, Height: 480}
		var out []string
		for _, one := range s.variables(item) {
			switch one[0] {
			case "paper", "ink", "accent", "red":
				out = append(out, one[1])
			}
		}
		return out // red, paper, ink, accent
	}
	value := Item{Widget: Find(HAValue)}
	assert.Equal(t, []string{"#f00", "#fff", "#000", "#00f"}, colors(InksSix, value))
	assert.Equal(t, []string{"#fff", "#f00", "#fff", "#fff"}, colors(InksSix, Item{Widget: &Widget{Manifest: Manifest{Color: Red}}}), "its widget's own")
	assert.Equal(t, []string{"#000", "#b5743a", "#000", "#000"}, colors(InksSix, Item{Widget: Find(Date)}), "mixed, as dark as a photo")
	assert.Equal(t, []string{"#000", "#fff", "#000", "#000"}, colors(InksGray, Item{Widget: Find(Date)}))
	value.Color = Yellow
	assert.Equal(t, []string{"#000", "#ff0", "#000", "#000"}, colors(InksSix, value))
	assert.Equal(t, "#fff", colors(InksGray, value)[1], "no text on dots")
	value.Color = Blue
	assert.Equal(t, []string{"#fff", "#000", "#fff", "#fff"}, colors(InksFour, value), "it has none")
	// Nothing on a card is in the color of its paper
	for _, inks := range []Inks{InksSix, InksFour, InksGray, InksTwo, InksAny} {
		for _, color := range Colors {
			value.Color = color
			got := colors(inks, value)
			for _, on := range []int{0, 2, 3} {
				assert.NotEqual(t, got[1], got[on], "%v %s", inks, color)
			}
		}
	}
}

func TestTextAndAccentColors(t *testing.T) {
	colors := func(layout string, inks Inks, color, text, accent string) []string {
		item := Item{Zone: ZoneCards, Widget: Find(HAChart), Color: color, Text: text, Accent: accent}
		page := Page{Layout: layout, Items: []Item{item}}
		require.NoError(t, page.Check())
		s := Scene{Page: page, Inks: inks, Width: 800, Height: 480}
		var out []string
		for _, one := range s.variables(item) {
			if slices.Contains([]string{"ink", "accent", "red"}, one[0]) {
				out = append(out, one[1])
			}
		}
		return out // red, ink, accent
	}
	dash := LayoutDashboard
	assert.Equal(t, []string{"#f00", "#0f0", "#00f"}, colors(dash, InksSix, White, Green, ""), "only its text")
	assert.Equal(t, []string{"#b5743a", "#000", "#b5743a"}, colors(dash, InksSix, White, "", Orange), "all that stands out")
	assert.Equal(t, []string{"#fff", "#fff", "#fff"}, colors(dash, InksSix, Orange, White, ""), "as its text, on a colored card")
	assert.Equal(t, []string{"#ff0", "#fff", "#ff0"}, colors(dash, InksSix, Black, "", Yellow))
	assert.Equal(t, []string{"#8ecae6", "#123456", "#8ecae6"}, colors(dash, InksAny, White, "#123456", "#8ecae6"))
	assert.Equal(t, []string{"#f00", "#000", "#00f"}, colors(dash, InksSix, White, "#ffffff", ""), "not white on white")
	assert.Equal(t, []string{"#f00", "#000", "#00f"}, colors(dash, InksSix, White, "", White), "nor does that change others")
	assert.Equal(t, []string{"#00f", "#000", "#00f"}, colors(dash, InksSix, White, "", Blue))
	assert.Equal(t, []string{"#fff", "#fff", "#fff"}, colors(LayoutHTML, InksSix, "", White, White), "the page can be dark there")
	assert.Equal(t, []string{"#fff", "#fff", "#fff"}, colors(LayoutHTML, InksTwo, "", White, ""), "nor is what it lacks black then")
	assert.Equal(t, []string{"#f00", "#fff", "#fff"}, colors(LayoutHTML, InksFour, "", White, ""))
	// The icon in a dot can be seen in any
	on := func(layout string, inks Inks, color, text, accent string) string {
		item := Item{Zone: ZoneCards, Widget: Find(HAValue), Color: color, Text: text, Accent: accent}
		s := Scene{Page: Page{Layout: layout}, Inks: inks, Width: 800, Height: 480}
		for _, one := range s.variables(item) {
			if one[0] == "on-accent" {
				return one[1]
			}
		}
		return ""
	}
	assert.Equal(t, "#fff", on(dash, InksSix, White, "", ""))
	assert.Equal(t, "#b5743a", on(dash, InksSix, Orange, "", ""), "the card's")
	assert.Equal(t, "#b5743a", on(dash, InksSix, Orange, Black, ""))
	assert.Equal(t, "#fff", on(dash, InksSix, Black, Blue, ""), "a dot is as the text")
	assert.Equal(t, "#000", on(dash, InksSix, Yellow, White, ""))
	assert.Equal(t, "#000", on(dash, InksFour, White, Yellow, ""))
	assert.Equal(t, "#000", on(dash, InksSix, White, "", Yellow))
	assert.Equal(t, "#000", on(dash, InksSix, White, "", "#8ecae6"))
	assert.Equal(t, "#fff", on(dash, InksSix, Black, "", Blue))
	assert.Equal(t, "#000", on(dash, InksSix, Yellow, "", White))
	assert.Equal(t, "#000", on(LayoutHTML, InksSix, "", "", White))
	assert.Equal(t, "#000", on(LayoutHTML, InksTwo, "", White, ""))
	// What a panel lacks can still be seen
	for _, inks := range []Inks{InksFour, InksGray, InksTwo} {
		for _, paper := range append(Colors, "#8ecae6") {
			for _, pen := range append(Colors, "#3d004a", "#8ecae6") {
				s := Scene{Page: Page{Layout: dash}, Inks: inks}
				on, ink, accent := s.itemColors(Item{Zone: ZoneCards, Widget: Find(HAChart), Color: paper, Text: pen, Accent: pen})
				assert.NotEqual(t, on, ink, "%v %s on %s", inks, pen, paper)
				assert.NotEqual(t, on, accent, "%v %s on %s", inks, pen, paper)
			}
		}
	}
	for _, bad := range []Item{{Zone: ZoneCards, Text: "pink"}, {Zone: ZoneCards, Accent: "#fff"}, {Zone: ZoneStart, Text: Red}} {
		bad.Widget = Find(Date)
		page := Page{Layout: dash, Items: []Item{bad}}
		assert.ErrorContains(t, page.Check(), "can have a color")
	}
}

// A color to pick has to change something, and has to be there to pick.
func TestAccentIsNamedWhereThereIsOne(t *testing.T) {
	has := regexp.MustCompile(`var\(--(accent|red|yellow|blue|green)\)|\bdot\b`)
	for _, w := range All() {
		assert.Equal(t, has.MatchString(w.HTML) && !w.Edge, w.Accent != "", w.ID)
	}
}

func TestCardOfAnyColor(t *testing.T) {
	card := func(inks Inks, color string, preview bool) []string {
		item := Item{Zone: ZoneCards, Widget: Find(HAValue), Color: color}
		page := Page{Layout: LayoutDashboard, Items: []Item{item}}
		require.NoError(t, page.Check())
		s := Scene{Page: page, Inks: inks, Preview: preview}
		paper, ink, _ := s.itemColors(item)
		return []string{paper, ink}
	}
	assert.Equal(t, []string{"#8ecae6", "#000"}, card(InksSix, "#8ecae6", true), "as picked on a screen")
	assert.Equal(t, []string{"#6f9eb3", "#000"}, card(InksSix, "#8ecae6", false), "a panel's paper is darker")
	assert.Equal(t, []string{"#8ecae6", "#000"}, card(InksAny, "#8ecae6", false), "the frame sees to that")
	assert.Equal(t, []string{"#30003a", "#fff"}, card(InksSix, "#3d004a", false))
	assert.Equal(t, []string{"#f00", "#fff"}, card(InksSix, "#ff0000", false), "one of its inks")
	assert.Equal(t, []string{"#000", "#fff"}, card(InksGray, "#3d004a", false), "no text on dots")
	assert.Equal(t, []string{"#fff", "#000"}, card(InksTwo, "#8ecae6", false))
	for _, bad := range []string{"#8ECAE6", "#fff", "8ecae6", "#8ecae6;", "url(x)"} {
		page := Page{Layout: LayoutDashboard, Items: []Item{{Zone: ZoneCards, Widget: Find(Date), Color: bad}}}
		assert.ErrorContains(t, page.Check(), "can have a color", bad)
	}
}

// A page with a panel fits a frame hung either way.
func TestTurned(t *testing.T) {
	page := Page{Layout: LayoutPanel}
	for _, item := range [][2]string{{ZonePhoto, Photo}, {ZoneStart, Date}, {ZoneStart, Weather}, {ZoneBody, Calendar}} {
		page.Items = append(page.Items, Item{Zone: item[0], Widget: Find(item[1])})
	}
	zones := func(p Page) (out []string) {
		for _, item := range p.Items {
			out = append(out, item.Zone)
		}
		return out
	}
	upright := page.Turned(480, 800)
	assert.Equal(t, LayoutStrip, upright.Layout)
	assert.Equal(t, []string{ZonePhoto, ZoneStart, ZoneEnd, ZoneBody}, zones(upright))
	assert.NoError(t, upright.Check())
	assert.Equal(t, []string{ZonePhoto, ZoneStart, ZoneStart, ZoneBody}, zones(page), "a copy")
	assert.Equal(t, page, page.Turned(800, 480))
	assert.Equal(t, page, upright.Turned(800, 480))
	overlay := Page{Layout: LayoutOverlay}
	assert.Equal(t, overlay, overlay.Turned(480, 800))
	page.Items = append(page.Items, Item{Zone: ZoneBody, Widget: Find(HAChart)})
	assert.Equal(t, page, page.Turned(480, 800), "a chart has no room below")
}
