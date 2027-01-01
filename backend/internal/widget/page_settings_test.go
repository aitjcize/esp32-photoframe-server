package widget

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsInMarkup(t *testing.T) {
	page, clean, err := parseMarkup(`<setting id="tone" type="choice" label=" Tone &amp; more " hint="Of it" options="Warm, Cool ,Gray" default="Cool"></setting>
<setting id="large" type="switch" label="Large"/>
<SETTING id="bare" type="choice" label="Bare" options="A,B" default="">
<h1>Hi</h1>`, false)
	require.NoError(t, err)
	assert.Equal(t, Settings{
		{Key: "tone", Type: TypeChoice, Label: "Tone & more", Hint: "Of it", Options: []string{"Warm", "Cool", "Gray"}, Default: "Cool"},
		{Key: "large", Type: TypeSwitch, Label: "Large", Default: false},
		{Key: "bare", Type: TypeChoice, Label: "Bare", Options: []string{"A", "B"}, Default: "A"},
	}, page.Settings)
	assert.Equal(t, "<h1>Hi</h1>", strings.TrimSpace(clean), "nothing of them is on the page")

	var many strings.Builder
	for i := range maxPageSettings + 1 {
		fmt.Fprintf(&many, `<setting id="s%d" type="switch" label="S"></setting>`, i)
	}
	_, err = ParseMarkup(many.String())
	assert.ErrorContains(t, err, "up to 12 settings")
	assert.Len(t, PageSettings(LayoutHTML, many.String()), maxPageSettings, "the page is still good")
	assert.Empty(t, PageSettings(LayoutHTML, "<p>"))
	assert.Empty(t, PageSettings(LayoutPanel, ""))
}

// The page's CSS goes by what is chosen, and by what the HTML starts with if
// that is nothing it has.
func TestPageOfHTMLWithSettings(t *testing.T) {
	t.Parallel()
	p := painter(t)
	s := htmlScene(t, 80, 48, `<setting id="tone" type="choice" label="Tone" options="Warm, A &quot;b&quot;" default="Warm"></setting>
<setting id="full" type="switch" label="Full" default="true"></setting>
<style>
  div { height: 100vh; }
  [data-tone="Warm"] div { background: #ff0000; }
  [data-tone='A "b"'] div { background: #0000ff; }
  :root:not([data-full]) div { height: 50vh; }
</style><div></div>`)
	at := func(settings map[string]any, y int) color.Color {
		s.Settings = settings
		return paint(t, p, s).Image.At(40, y)
	}
	warm, cool := at(nil, 40), at(map[string]any{"tone": `A "b"`}, 40)
	assert.NotEqual(t, warm, cool)
	assert.Equal(t, warm, at(map[string]any{"tone": "Gone", "other": 1, "full": nil}, 40))
	assert.NotEqual(t, warm, at(map[string]any{"full": false}, 40))
	assert.Equal(t, warm, at(map[string]any{"full": false}, 10))
}

// How dark the photo is behind the text, also in the HTML made of the page.
func TestBackdropOfAnOverlay(t *testing.T) {
	t.Parallel()
	p := painter(t)
	before := 256
	for _, strength := range []string{"None", "Light", "Medium", "Strong"} {
		page := Page{Layout: LayoutOverlay, Settings: map[string]any{"backdrop": strength}, Items: []Item{
			{ID: "photo", Zone: ZonePhoto, Widget: Find(Photo)}, {ID: "date", Zone: ZoneStart, Widget: Find(Date)}}}
		s := scene(LayoutOverlay, 800, 480)
		s.Page, s.Photo = page, solid(800, 480, color.White)
		gray := func(s Scene, y int) int {
			r, _, _, _ := paint(t, p, s).Image.At(700, y).RGBA()
			return int(r >> 8)
		}
		now := gray(s, 475)
		assert.Less(t, now, before, strength)
		if strength == "None" {
			assert.Equal(t, 255, now)
		}
		before = now
		assert.Equal(t, 255, gray(s, 100), "the photo itself stays")

		source := MarkupOf(page)
		assert.Contains(t, source, fmt.Sprintf("  default=%q\n", strength))
		assert.Equal(t, layoutSettings[LayoutOverlay][0].Options, PageSettings(LayoutHTML, source)[0].Options)
		own := htmlScene(t, 800, 480, source)
		assert.Equal(t, map[string]any{"backdrop": strength}, own.choices())
	}
	s := scene(LayoutOverlay, 800, 480, Item{Zone: ZonePhoto, Widget: Find(Photo)})
	assert.Equal(t, ` data-backdrop="Medium"`, s.dataAttributes(), "as it always was")
	for _, layout := range Layouts() {
		assert.Equal(t, layout.ID == LayoutOverlay, len(layout.Settings) > 0, layout.ID)
	}
}
