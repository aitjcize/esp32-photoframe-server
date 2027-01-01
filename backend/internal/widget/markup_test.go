package widget

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlacesInMarkup(t *testing.T) {
	page, clean, err := parseMarkup(`<!DOCTYPE html>
<style>#date > b { color: #fff } /* <widget> */</style>
<!-- <widget type="none"> -->
<widget type="core/date" format="long" color="Orange" text-color="White" accent-color="#8ECAE6" class="a b"/>
<WIDGET type="core/ha-chart" hours="48" title="A &amp; B" form="panel" data-x="1"></WIDGET>
<widget type="core/date">old words</widget>
<placeholder id="left" label=" Left card "></placeholder>
<placeholder type="core/weather" form="strip"/>`, false)
	require.NoError(t, err)
	places := page.Places
	require.Len(t, places, 5)
	assert.Equal(t, Place{ID: "date", Widget: Find(Date), Zone: ZoneCards, Color: Orange, Text: White, Accent: "#8ecae6", Settings: map[string]any{"format": "long"}}, places[0])
	assert.Equal(t, map[string]any{"hours": 48.0, "title": "A & B"}, places[1].Settings)
	assert.Equal(t, SizePanel, places[1].Zone)
	assert.Equal(t, "date-2", places[2].ID)
	assert.Equal(t, Place{ID: "left", Open: true, Label: "Left card", Zone: ZoneCards, Settings: map[string]any{}}, places[3])
	assert.Equal(t, "weather", places[4].ID)
	assert.True(t, places[4].Open)
	assert.Contains(t, clean, `class="a b" id="date"></widget>`, "closed, or all that follows were in it")

	again, err := ParseMarkup(clean)
	require.NoError(t, err)
	assert.Equal(t, places, again.Places)
}

func TestWhatIsWrongWithMarkup(t *testing.T) {
	for source, says := range map[string]string{
		"<p>\n<script>1</script>":                                                   "line 2: <script>: pages can't have scripts",
		"\n\n<iframe></iframe>":                                                     "line 3: <iframe>",
		`<img src="https://example.com/a.png">`:                                     "can't load files",
		"<widget></widget>":                                                         "needs a type",
		`<widget type="core/clock"></widget>`:                                       `no widget "core/clock"; there are core/`,
		`<widget type="core/date" form="big"></widget>`:                             "form is card, strip, panel or overlay",
		`<widget type="core/photo" form="strip"></widget>`:                          "core/photo has no form",
		`<widget type="core/date" id="A B"></widget>`:                               "the id",
		`<widget type="core/date" color="pink"></widget>`:                           "color is for cards, and one of white",
		`<widget type="core/date" form="strip" color="red"></widget>`:               "color is for cards",
		`<widget type="core/date" text-color="pink"></widget>`:                      "text-color is for cards, and one of white",
		`<widget type="core/date" form="strip" accent-color="red"></widget>`:        "accent-color is for cards",
		`<widget type="core/ha-value" entity="sensor.a"></widget>`:                  "entity is chosen on each frame",
		`<widget type="core/date" size="2"></widget>`:                               `core/date has no setting "size"; it has format`,
		`<widget type="core/ha-chart" hours="many"></widget>`:                       "hours is a number",
		`<widget type="core/ha-chart" hours="9999"></widget>`:                       "Hours to show: out of range",
		`<placeholder title="A"></placeholder>`:                                     "title is for a placeholder with a type",
		"<widget type=\"core/date\">\n<p>":                                          "line 1: this place has no end before line 2",
		"\n<widget type=\"core/date\">":                                             "line 2: this place has no end",
		`<placeholder id="a"></placeholder><placeholder id="a"/>`:                   `two places with the id "a"`,
		`<widget type="core/date"></placeholder><widget type="core/date"></widget>`: "close it with </widget>",
		`<select><widget type="core/date"></widget></select>`:                       "can't be a widget inside",
		`<noscript><widget type="core/date"></widget></noscript>`:                   "noscript",
		"<p>\n<svg><widget type=\"core/date\"></widget></svg></p>":                  "ine 2: there can't be a widget inside",
		`<p id="slot-0"></p>`:                                                       "can't start with slot-",
		strings.Repeat("a", MaxMarkup+1):                                            "larger than",
		`<placeholder label="` + strings.Repeat("a", 61) + `"></placeholder>`:       "longer than 60",
	} {
		_, err := ParseMarkup(source)
		if assert.Error(t, err, source[:min(len(source), 80)]) {
			assert.Contains(t, err.Error(), says)
		}
	}
}

// htmlScene has the widgets its places name.
func htmlScene(t *testing.T, w, h int, source string) Scene {
	t.Helper()
	page, err := ParseMarkup(source)
	require.NoError(t, err)
	places := page.Places
	s := scene(LayoutHTML, w, h)
	s.Photo, s.HTML, s.Vacant = nil, source, map[string]string{}
	for _, p := range places {
		if p.Widget == nil {
			s.Vacant[p.ID] = p.Label
			continue
		}
		s.Items = append(s.Items, Item{ID: p.ID, Zone: p.Zone, Color: p.Color, Scale: p.Scale, Widget: p.Widget, Settings: p.Settings, Sample: true})
	}
	require.NoError(t, s.Check())
	return s
}

func TestPageOfHTML(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := htmlScene(t, 800, 480, `
<style>
  /* Names our own layouts have too */
  .page { display: flex; height: 100vh; }
  .card, .zone { flex: 1; background: #00f; }
  #top { background: #fff; }
  div * { padding: 0; } .page div { display: block; }
  .over { position: absolute; left: 200px; top: 100px; width: 50px; height: 50px; background: #0f0; z-index: 3; }
</style>
<div class="page">
  <div class="zone"></div>
  <widget id="date" type="core/date" color="red" style="flex: 1"></widget>
  <div id="top" style="flex: 1"><widget type="core/calendar" form="panel"></widget></div>
  <placeholder id="later" label="Later"></placeholder>
</div>
<div class="over"></div>`)
	res := paint(t, p, s)
	for _, item := range res.Items {
		assert.NoError(t, item.Err)
		assert.False(t, item.Cut)
		assert.NotEmpty(t, item.Text)
	}
	at := func(x, y int) color.RGBA {
		r, g, b, _ := res.Image.At(x, y).RGBA()
		return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255}
	}
	assert.Equal(t, color.RGBA{0x2a, 0x4d, 0xb0, 255}, at(20, 400), "its own colors")
	assert.Equal(t, color.RGBA{0xb3, 0x26, 0x0e, 255}, at(520, 470), "a card with a color, to its edge")
	assert.Equal(t, color.RGBA{255, 255, 255, 255}, at(790, 470), "nothing is seen of a place without a widget")
	assert.Equal(t, color.RGBA{0x3d, 0x8a, 0x4a, 255}, at(220, 120))

	// In a preview it is there to be picked
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, boxes, whole, err := p.PreviewJPEG(ctx, s)
	require.NoError(t, err)
	assert.True(t, whole)
	require.Len(t, boxes, 3)
	assert.Equal(t, []string{"date", "calendar", "later"}, []string{boxes[0].ID, boxes[1].ID, boxes[2].ID})
	assert.Equal(t, -1, boxes[2].Item)
	assert.Greater(t, boxes[2].Width, 20.0)
	assert.Contains(t, boxes[1].Text, "Dentist")
}

// What the page has on top of a widget stays there.
// Should a widget be gone, the others stay where they are.
func TestHTMLWithAWidgetThatIsGone(t *testing.T) {
	item := Item{ID: "date", Zone: ZoneCards, Widget: Find(Date)}
	s := Scene{Width: 800, Height: 480, Page: Page{Layout: LayoutHTML, Items: []Item{item},
		HTML: `<i><widget type="old/date" id="top"></widget></i><b><widget type="core/date"></widget></b>`}}
	for range 20 {
		out, err := s.markup(func(int) bool { return true })
		require.NoError(t, err)
		assert.Contains(t, out, `<i></i><b><widget id="date"`)
	}
}

func TestMarkupHasTheColors(t *testing.T) {
	source := MarkupOf(Page{Layout: LayoutDashboard, Items: []Item{
		{Zone: ZoneCards, Widget: Find(HAChart), Color: Black, Text: Yellow, Accent: "#8ecae6"}, {Zone: ZoneCards, Widget: Find(Date)}}})
	page, err := ParseMarkup(source)
	require.NoError(t, err)
	places := page.Places
	require.Len(t, places, 2)
	assert.Equal(t, []string{Black, Yellow, "#8ecae6"}, []string{places[0].Color, places[0].Text, places[0].Accent})
	assert.Equal(t, []string{Orange, "", ""}, []string{places[1].Color, places[1].Text, places[1].Accent})
}

// The main photo of a layout has no date on it, and as HTML it stays so.
func TestMarkupHasOnlySettingsOfUse(t *testing.T) {
	photo := func(zone string, taken bool) Item {
		return Item{Zone: zone, Widget: Find(Photo), Settings: map[string]any{"taken": taken, "format": "2006-01-02"}}
	}
	assert.Contains(t, MarkupOf(Page{Layout: LayoutDashboard, Items: []Item{photo(ZoneCards, true)}}), ` taken="true" format="2006-01-02"`)
	assert.NotContains(t, MarkupOf(Page{Layout: LayoutDashboard, Items: []Item{photo(ZoneCards, false)}}), "format=")
	assert.NotContains(t, MarkupOf(Page{Layout: LayoutPanel, Items: []Item{photo(ZonePhoto, true)}}), "taken=")
}

// What goes on from a layout can have placeholders in it, and widgets that have
// nothing to show.
func TestMarkupOfLayoutsGoesOn(t *testing.T) {
	t.Parallel()
	p := painter(t)
	date := Item{Zone: ZoneStart, Widget: Find(Date)}
	source := MarkupOf(Page{Layout: LayoutDashboard, Items: []Item{date, {Zone: ZoneCards, Widget: Find(Date)}}})
	source = strings.Replace(source, `<widget type="core/date" form="strip"></widget>`, `<placeholder id="top" type="core/date" form="strip"></placeholder>`, 1)
	res := paint(t, p, htmlScene(t, 800, 480, source))
	require.Len(t, res.Items, 2)
	_, boxes, _, err := p.PreviewJPEG(context.Background(), htmlScene(t, 800, 480, source))
	require.NoError(t, err)
	require.Len(t, boxes, 2)
	assert.Greater(t, boxes[0].Height, 10.0, "the heading is there")

	// No line above a calendar without events
	s := htmlScene(t, 800, 480, MarkupOf(Page{Layout: LayoutPanel, Items: []Item{{Zone: ZoneBody, Widget: Find(Calendar)}}}))
	for i := range s.Items {
		s.Items[i].Sample = false
	}
	res = paint(t, p, s)
	for y := range 480 {
		r, _, _, _ := res.Image.At(720, y).RGBA()
		require.Greater(t, r>>8, uint32(250), "all white at %d", y)
	}
}

// A list has the room that is left, wherever the page puts it.
func TestHTMLWithALongList(t *testing.T) {
	t.Parallel()
	p := painter(t)
	var day []string
	for i := range 12 {
		day = append(day, fmt.Sprint("Event ", i))
	}
	const list = `<widget type="core/calendar" form="panel" max="10"></widget>`
	for _, css := range []string{"", "justify-content: center", "justify-content: flex-end", "justify-content: space-between"} {
		s := htmlScene(t, 800, 480, `<main style="display: flex; flex-direction: column; height: 100vh; padding: 20px; `+css+`">
			<div style="height: 150px"></div><aside style="width: 300px">`+list+`</aside><div style="height: 70px; margin-top: auto !important; align-self: flex-end; width: 9px"></div></main>`)
		s.Items[0].Sample, s.Sources = false, map[string]Source{"calendar": always(dayOf(day...))}
		_, boxes, _, err := p.PreviewJPEG(context.Background(), s)
		require.NoError(t, err)
		require.Len(t, boxes, 1)
		assert.InDelta(t, 170, boxes[0].Y, 1, css)
		assert.LessOrEqual(t, boxes[0].Y+boxes[0].Height, 391.0, css)
		assert.Greater(t, boxes[0].Height, 180.0, css)
	}
}

// What the page's own CSS goes by is still there when it is drawn.
func TestPlacesKeepWhatCSSGoesBy(t *testing.T) {
	s := htmlScene(t, 800, 480, `<placeholder id="a" type="core/date" data-area="top" aria-label="Day"></placeholder><widget type="core/date" id="b" color="blue"></widget>`)
	out, err := s.markup(func(int) bool { return true })
	require.NoError(t, err)
	assert.Contains(t, out, `<placeholder id="a" data-area="top" aria-label="Day"`)
	assert.Contains(t, out, `is-card=""`)
	assert.NotContains(t, out, "core/date")
	// An element's id isn't a color
	s.HTML = `<svg><rect style="fill: url(#abc); stroke: #f00" fill="#0000ff"></rect></svg>`
	out, err = s.markup(func(int) bool { return true })
	require.NoError(t, err)
	assert.Contains(t, out, "url(#abc)")
	assert.Contains(t, out, "stroke: #b3260e")
	assert.Contains(t, out, `fill="#2a4db0"`)
}

func TestHTMLOverAWidget(t *testing.T) {
	t.Parallel()
	p := painter(t)
	photo := `<widget type="core/photo" style="position: absolute; inset: 0"></widget>`
	over := `<div style="position: absolute; inset: 50% 0 0; background: #123456"></div>`
	at := func(html string) color.Color {
		return color.RGBAModel.Convert(paint(t, p, htmlScene(t, 400, 300, html)).Image.At(200, 250))
	}
	assert.Equal(t, color.RGBA{0x12, 0x34, 0x56, 255}, at(photo+over))
	assert.NotEqual(t, color.RGBA{0x12, 0x34, 0x56, 255}, at(over+photo))
}

// A preview for a panel without colors has none, also not in its photos.
func TestPreviewInGrays(t *testing.T) {
	t.Parallel()
	p := painter(t)
	for _, inks := range []Inks{InksSix, InksGray, InksTwo} {
		s := htmlScene(t, 400, 300, `<div style="position: fixed; inset: 50% 0 0; background: #3a7bd5"></div><widget type="core/photo" style="height: 50vh"></widget>`)
		s.Inks = inks
		shot, _, _, err := p.PreviewJPEG(context.Background(), s)
		require.NoError(t, err)
		img, err := jpeg.Decode(bytes.NewReader(shot))
		require.NoError(t, err)
		most := 0
		for _, at := range [][2]int{{40, 20}, {200, 120}, {200, 200}, {399, 299}} {
			r, g, b, _ := img.At(at[0], at[1]).RGBA()
			most = max(most, int(max(r, g, b)>>8)-int(min(r, g, b)>>8))
		}
		assert.Equal(t, inks == InksSix, most > 8, "%v: %d", inks, most)
	}
}

// Larger text is drawn larger, and in the same place.
func TestHTMLScalesAWidgetsText(t *testing.T) {
	t.Parallel()
	p := painter(t)
	inked := func(scale string) (dark int) {
		res := paint(t, p, htmlScene(t, 400, 300, `<widget type="core/ha-value" style="height: 100vh" `+scale+`></widget>`))
		assert.False(t, res.Items[0].Cut)
		for x := 0; x < 400; x++ {
			for y := 0; y < 300; y++ {
				if r, _, _, _ := res.Image.At(x, y).RGBA(); r>>8 < 100 {
					dark++
				}
			}
		}
		return dark
	}
	assert.Greater(t, inked(`scale="1.5"`), inked("")*3/2)
	for _, bad := range []string{"0", "9", "large", "NaN", "-1", ""} {
		_, err := ParseMarkup(`<widget type="core/date" scale="` + bad + `"></widget>`)
		assert.ErrorContains(t, err, "from 0.5 to 4", bad)
	}
}

// A widget is drawn in the size it has before it is turned or scaled.
func TestHTMLTurnsAWidget(t *testing.T) {
	t.Parallel()
	p := painter(t)
	const box = `<div style="position: absolute; overflow: hidden; left: 100px; top: 50px; width: 200px; height: 200px%s"><widget type="core/date" style="height: 100%%"></widget></div>`
	plain := paint(t, p, htmlScene(t, 400, 300, fmt.Sprintf(box, "")))
	half := paint(t, p, htmlScene(t, 400, 300, fmt.Sprintf(box, "; transform: scale(0.5)")))
	assert.Equal(t, plain.Items[0].Text, half.Items[0].Text)
	assert.False(t, half.Items[0].Cut)
	// Its size says nothing of this one
	assert.False(t, paint(t, p, htmlScene(t, 400, 300, fmt.Sprintf(box, "; rotate: 180deg"))).Items[0].Cut)
	ink := func(res Result) image.Rectangle {
		var out image.Rectangle
		for x := 0; x < 400; x++ {
			for y := 0; y < 300; y++ {
				if r, _, _, _ := res.Image.At(x, y).RGBA(); r>>8 < 100 {
					out = out.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		return out
	}
	assert.InDelta(t, ink(plain).Dy()/2, ink(half).Dy(), 3)
	assert.InDelta(t, ink(plain).Dx()/2, ink(half).Dx(), 3)
}

func TestColorsInMarkup(t *testing.T) {
	css := `#bed, a:hover #add { color: #F00; border: 1px solid #ffffff } @media (x) { #fee { background: #e8954a } } i { fill: #1234567 }`
	assert.Equal(t, `#bed, a:hover #add { color: #b3260e; border: 1px solid #fff } @media (x) { #fee { background: #e8954a } } i { fill: #1234567 }`, paints(css))
}

// Every layout can be gone on with as HTML, and then looks about the same.
// A layout is drawn from the same HTML as its owner gets to go on from.
func TestLayoutsAreHTML(t *testing.T) {
	t.Parallel()
	p := painter(t)
	item := func(zone, widget, card, color string) Item {
		return Item{Zone: zone, Widget: Find(widget), Card: card, Color: color, Settings: map[string]any{}, Sample: true}
	}
	for layout, items := range map[string][]Item{
		LayoutDashboard: {
			item(ZoneStart, Date, "", ""), item(ZoneEnd, Weather, "", ""), item(ZoneCards, HAChart, CardLarge, "#8ecae6"),
			item(ZoneCards, Date, "", Orange), item(ZoneCards, Weather, "", ""), item(ZoneCards, Calendar, CardWide, Blue),
		},
		LayoutPanel:   {item(ZoneStart, Date, "", ""), item(ZoneStart, Weather, "", ""), item(ZoneBody, Calendar, "", "")},
		LayoutStrip:   {item(ZoneStart, Date, "", ""), item(ZoneEnd, Weather, "", ""), item(ZoneBody, Calendar, "", "")},
		LayoutOverlay: {item(ZoneStart, Date, "", ""), item(ZoneEnd, Weather, "", "")},
	} {
		for _, size := range [][2]int{{800, 480}, {480, 800}} {
			s := scene(layout, size[0], size[1], slices.Clone(items)...)
			s.Photo = solid(size[0], size[1], color.White) // The same as none
			own := htmlScene(t, size[0], size[1], MarkupOf(s.Page))
			own.Now = s.Now
			if HasPhoto(layout) { // It has no widget for the photo here
				own.Items = slices.DeleteFunc(own.Items, func(i Item) bool { return i.Widget.ID == Photo })
				own.HTML = strings.Replace(own.HTML, `<widget type="core/photo" class="photo"></widget>`, `<div class="photo"></div>`, 1)
			}
			was, now := paint(t, p, s), paint(t, p, own)
			require.Len(t, now.Items, len(was.Items))
			for i := range was.Items {
				assert.Equal(t, was.Items[i].Text, now.Items[i].Text, "%s %v", layout, size)
			}
			other := 0
			for x := range size[0] {
				for y := range size[1] {
					a, _, _, _ := was.Image.At(x, y).RGBA()
					b, _, _, _ := now.Image.At(x, y).RGBA()
					if max(a, b)-min(a, b) > 0x3000 {
						other++
					}
				}
			}
			assert.Less(t, other, size[0]*size[1]/2000, "%s %v", layout, size)
		}
	}
}

func TestMarkupOfOtherLayouts(t *testing.T) {
	t.Parallel()
	p := painter(t)
	item := func(id, zone, widget, card string) Item {
		return Item{ID: id, Zone: zone, Widget: Find(widget), Card: card, Settings: map[string]any{}, Sample: true}
	}
	for layout, items := range map[string][]Item{
		LayoutDashboard: {item("when", ZoneStart, Date, ""), item("a", ZoneCards, Photo, CardLarge), item("b", ZoneCards, Date, ""), item("c", ZoneCards, Weather, ""), item("d", ZoneCards, Calendar, CardWide)},
		LayoutPanel:     {item("p", ZonePhoto, Photo, ""), item("b", ZoneStart, Date, ""), item("c", ZoneStart, Weather, ""), item("d", ZoneBody, Calendar, "")},
		LayoutStrip:     {item("p", ZonePhoto, Photo, ""), item("b", ZoneStart, Date, ""), item("c", ZoneEnd, Weather, "")},
		LayoutOverlay:   {item("p", ZonePhoto, Photo, ""), item("b", ZoneStart, Date, ""), item("c", ZoneEnd, Weather, "")},
	} {
		source := MarkupOf(Page{Layout: layout, Items: items})
		for _, size := range [][2]int{{800, 480}, {1200, 1600}} {
			s := htmlScene(t, size[0], size[1], source)
			require.Len(t, s.Items, len(items))
			res := paint(t, p, s)
			// What is at the right edge, which comes last of all to its place
			if c := res.Image.Bounds(); layout == LayoutOverlay {
				light := 0
				for x := c.Dx() * 3 / 4; x < c.Dx(); x++ {
					for y := c.Dy() * 3 / 4; y < c.Dy(); y++ {
						if r, g, b, _ := res.Image.At(x, y).RGBA(); r>>8 > 250 && g>>8 > 250 && b>>8 > 250 {
							light++
						}
					}
				}
				assert.Greater(t, light, 300, "the weather's letters")
			}
			for i, drawn := range res.Items {
				assert.Equal(t, items[i].ID, s.Items[i].ID, "its frames' settings stay")
				assert.NoError(t, drawn.Err)
				assert.False(t, drawn.Cut, "%s %v %s", layout, size, items[i].ID)
			}
		}
	}
	long := item("", ZoneCards, HAChart, "")
	long.Settings = map[string]any{"title": `A "b" <c>`, "hours": 12.0, "entity": "sensor.a"}
	page, err := ParseMarkup(MarkupOf(Page{Layout: LayoutDashboard, Items: []Item{long}}))
	require.NoError(t, err)
	places := page.Places
	assert.Equal(t, map[string]any{"title": `A "b" <c>`, "hours": 12.0}, places[0].Settings, "without what is of a frame")
}

// The guide is what people and their assistants write pages from.
func TestGuideForPages(t *testing.T) {
	t.Parallel()
	p := painter(t)
	guide, err := os.ReadFile("../../../skills/photoframe-pages/PAGE_HTML.md")
	require.NoError(t, err)
	examples := regexp.MustCompile("(?s)```html\n(.*?)```").FindAllStringSubmatch(string(guide), -1)
	require.NotEmpty(t, examples)
	for _, example := range examples {
		for _, size := range [][2]int{{800, 480}, {480, 800}} {
			for _, item := range paint(t, p, htmlScene(t, size[0], size[1], example[1])).Items {
				assert.NoError(t, item.Err)
				assert.False(t, strings.Contains(example[1], "<main>") && item.Cut, example[1])
			}
		}
	}
	for _, w := range All() {
		row := regexp.MustCompile("(?m)^\\| `" + w.ID + "`.*$").FindString(string(guide))
		cells := strings.Split(row, "|")
		if !assert.Len(t, cells, 7, w.ID) {
			continue
		}
		var own, ofFrame []string
		for _, s := range w.Settings {
			if s.OfFrame() {
				ofFrame = append(ofFrame, "`"+s.Key+"`")
			} else {
				own = append(own, "`"+s.Key+"`")
			}
		}
		assert.Equal(t, strings.Join(own, ", "), strings.TrimSpace(cells[4]), w.ID)
		assert.Equal(t, strings.Join(ofFrame, ", "), strings.TrimSpace(cells[5]), w.ID)
		var forms []string
		for _, size := range []string{SizeCard, SizeStrip, SizePanel, SizeOverlay} {
			if slices.Contains(w.Sizes, size) {
				forms = append(forms, size)
			}
		}
		assert.Equal(t, strings.Join(forms, ", "), strings.TrimSpace(cells[3]), w.ID)
	}
}
