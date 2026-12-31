package widget

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const goodManifest = `
api: 1
id: ada/room-climate
name: Room climate
version: 1.0.0
sizes: [strip, panel]
settings:
  where: { type: place, label: Where, required: true }
  format: { type: text, label: Date format, default: "15:04" }
  tone: { type: choice, label: Tone, options: [dark, light] }
data:
  now: { from: weather, place: $where }
  clock: { from: time, format: $format }
  year: { from: time, format: "2006" }
`

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(goodManifest))
	require.NoError(t, err)
	assert.Equal(t, "ada/room-climate", m.ID)
	var keys []string
	for _, s := range m.Settings {
		keys = append(keys, s.Key)
	}
	assert.Equal(t, []string{"where", "format", "tone"}, keys, "in the form's order")
	assert.Equal(t, DataSpec{From: "weather", Args: map[string]any{"place": "$where"}}, m.Data["now"])
}

func TestParseManifestTellsWhatIsWrong(t *testing.T) {
	for change, want := range map[[2]string]string{
		{"api: 1", ""}:                                   "api: missing",
		{"api: 1", "api: 9"}:                             "api: 9 is not known",
		{"ada/room-climate", "Room Climate"}:             "id:",
		{"name: Room climate", ""}:                       "name: missing",
		{"1.0.0", "one"}:                                 "version:",
		{"[strip, panel]", "[]"}:                         "sizes: name at least one",
		{"[strip, panel]", "[huge]"}:                     `"huge" is none of`,
		{"type: place", "type: spot"}:                    `type "spot" is none of`,
		{"label: Where, ", ""}:                           "setting where: label missing",
		{", options: [dark, light]", ""}:                 "setting tone: options go with",
		{"required: true", "requird: true"}:              "requird",
		{"sizes:", "shapes:"}:                            "shapes",
		{"from: weather", "from: moon"}:                  `from "moon" is none of`,
		{"place: $where", "city: $where"}:                "weather takes no city",
		{"place: $where", "place: $there"}:               "there is no setting there",
		{"place: $where", "place: $format"}:              "needs a setting of type place",
		{"place: $where", "place: Taipei"}:               "place must be a setting",
		{`format: "2006"`, `format: {a: b}`}:             "format must be a setting",
		{"where: { type: place", "Where: { type: place"}: `setting "Where"`,
	} {
		raw := strings.Replace(goodManifest, change[0], change[1], 1)
		require.NotEqual(t, goodManifest, raw, change[0])
		_, err := ParseManifest([]byte(raw))
		assert.ErrorContains(t, err, want, "%s -> %s", change[0], change[1])
	}
	_, err := ParseManifest(nil)
	assert.Error(t, err)
}

func folder(manifest, html, sample string) fstest.MapFS {
	return fstest.MapFS{
		"widget.yaml": {Data: []byte(manifest)}, "widget.html": {Data: []byte(html)}, "sample.json": {Data: []byte(sample)},
	}
}

func TestLoadTellsWhatIsWrongWithTheFiles(t *testing.T) {
	good := `{"settings":{"format":"15"},"data":{"now":{},"clock":{},"year":{}}}`
	w, err := Load(folder(goodManifest, "<p>hi</p>", good))
	require.NoError(t, err)
	assert.Equal(t, "<p>hi</p>", w.HTML)

	_, err = Load(folder(goodManifest, "", `{"settings":{"colour":1},"data":{"now":{},"clock":{},"moon":{}}}`))
	assert.ErrorContains(t, err, "data has no year")
	assert.ErrorContains(t, err, "widget.yaml has no data moon")
	assert.ErrorContains(t, err, "widget.yaml has no setting colour")
	_, err = Load(folder(goodManifest, "", `{`))
	assert.ErrorContains(t, err, "sample.json")
	_, err = Load(folder(goodManifest, strings.Repeat("a", maxFileSize+1), good))
	assert.ErrorContains(t, err, "widget.html: larger than 512 KB")
	_, err = Load(fstest.MapFS{})
	for _, name := range []string{"widget.yaml", "widget.html", "sample.json"} {
		assert.ErrorContains(t, err, name+": missing")
	}
}

func TestCoreWidgetsLoad(t *testing.T) {
	for _, id := range []string{Date, PhotoDate, Weather, Calendar} {
		w := Find(id)
		require.NotNil(t, w, id)
		assert.Equal(t, id, w.ID)
		assert.Equal(t, Sizes, w.Sizes, "every layout can show it")
	}
	assert.Nil(t, Find("core/clock"))
}
