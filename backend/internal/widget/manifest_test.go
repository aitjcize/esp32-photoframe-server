package widget

import (
	"encoding/json"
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
  format: { type: date_format, label: Date format, default: "15:04" }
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
		{"api: 1", ""}:                                       "api: missing",
		{"api: 1", "api: 9"}:                                 "api: 9 is not known",
		{"ada/room-climate", "Room Climate"}:                 "id:",
		{"name: Room climate", ""}:                           "name: missing",
		{"1.0.0", "one"}:                                     "version:",
		{"[strip, panel]", "[]"}:                             "sizes: name at least one",
		{"version:", "icon: moon\nversion:"}:                 `"moon" is none of`,
		{"[strip, panel]", "[huge]"}:                         `"huge" is none of`,
		{"type: place", "type: spot"}:                        `type "spot" is none of`,
		{"label: Where, ", ""}:                               "setting where: label missing",
		{", options: [dark, light]", ""}:                     "setting tone: options go with",
		{"type: place", "auto: true, type: place"}:           "setting where: auto goes with",
		{"type: place", "sizes: [card], type: place"}:        "setting where: sizes are some of",
		{"type: place", "with: format, type: place"}:         "setting where: with names a setting",
		{"required: true", "required: true, sizes: [strip]"}: "setting where: one that isn't always",
		{"tone: { type: choice, label: Tone, options: [dark, light] }",
			"tone: { type: switch, label: Tone, sizes: [strip] }\n  more: { type: text, label: More, with: tone }"}: "setting more: it has to be for sizes",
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
	_, err = Load(folder(goodManifest, "", `{"now":"6 pm","data":{"now":{},"clock":{},"year":{}}}`))
	assert.ErrorContains(t, err, "now is a time like")
	w, err = Load(folder(goodManifest, "", `{"now":"2027-01-01T18:00","data":{"now":{},"clock":{},"year":{}}}`))
	require.NoError(t, err)
	assert.Equal(t, "2027-01-01 18:00", SampleScene(w, SizeCard, 800, 480, InksGray, false).Now.Format("2006-01-02 15:04"))
	assert.Equal(t, "2026-12-31 09:30", SampleScene(Find(Date), SizeCard, 800, 480, InksGray, false).Now.Format("2006-01-02 15:04"))
	_, err = Load(folder(goodManifest, "", `{`))
	assert.ErrorContains(t, err, "sample.json")
	_, err = Load(folder(goodManifest, strings.Repeat("a", MaxFile+1), good))
	assert.ErrorContains(t, err, "widget.html: larger than 512 KB")
	_, err = Load(fstest.MapFS{})
	for _, name := range []string{"widget.yaml", "widget.html", "sample.json"} {
		assert.ErrorContains(t, err, name+": missing")
	}
}

func TestCoreWidgetsLoad(t *testing.T) {
	for i, w := range All() {
		require.NotNil(t, w, coreIDs[i])
		assert.Equal(t, coreIDs[i], w.ID)
	}
	for _, id := range []string{Date, Weather, Calendar} {
		assert.Equal(t, Sizes, Find(id).Sizes, "every layout can show it")
	}
	// What the web page gets of one
	data, err := json.Marshal(Find(HACamera))
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"core/ha-camera","name":"Camera","icon":"video","version":"1.0.0","sizes":["card"],"edge":true,
		"description":"A picture from a camera of Home Assistant, taken when the frame updates",
		"settings":[{"key":"entity","type":"ha_entity","label":"Camera","domain":["camera","image"],"required":true}]}`, string(data))
	assert.Nil(t, Find("core/clock"))
}

const homeManifest = `
api: 1
id: ada/room
name: Room
version: 1.0.0
sizes: [card]
settings:
  sensor: { type: ha_entity, label: Sensor, domain: sensor }
  people: { type: ha_entity, label: People, domain: [person, device_tracker], multiple: true }
  hours: { type: number, label: Hours, min: 1, max: 48 }
data:
  past: { from: home_assistant.history, entity: $sensor, hours: 24 }
  home: { from: home_assistant.states, entities: $people }
`

func TestManifestWithHomeAssistant(t *testing.T) {
	m, err := ParseManifest([]byte(homeManifest))
	require.NoError(t, err)
	assert.EqualValues(t, []string{"sensor"}, m.Settings[0].Domain)
	assert.EqualValues(t, []string{"person", "device_tracker"}, m.Settings[1].Domain)
	for change, want := range map[[2]string]string{
		{"entity: $sensor", "entity: sensor.kitchen"}:                                                  "entity must be a setting", // Its author can't pick for the user
		{"entity: $sensor", "entity: $people"}:                                                         "multiple: false",
		{"entities: $people", "entities: $sensor"}:                                                     "multiple: true",
		{"hours: 24", "hours: day"}:                                                                    "hours must be a setting",
		{"home_assistant.history", "home_assistant.state"}:                                             "takes no hours",
		{"home_assistant.states", "home_assistant.call"}:                                               "is none of",
		{"domain: sensor }", `domain: "a b" }`}:                                                        "not a kind of entity",
		{"type: number,", "type: number, domain: sensor,"}:                                             "domain and multiple go with",
		{"home_assistant.history, entity: $sensor, hours: 24", "home_assistant.todo, entity: $sensor"}: "must have the domain todo",
	} {
		raw := strings.Replace(homeManifest, change[0], change[1], 1)
		require.NotEqual(t, homeManifest, raw, change[0])
		_, err := ParseManifest([]byte(raw))
		assert.ErrorContains(t, err, want, "%s -> %s", change[0], change[1])
	}
}

func TestSettingCheck(t *testing.T) {
	low, high := 1.0, 5.0
	many := make([]any, maxEntities+1)
	for i := range many {
		many[i] = "sensor.a"
	}
	place := func(lat, lon any) any { return map[string]any{"lat": lat, "lon": lon} }
	called := func(name any) any { return map[string]any{"lat": 25.0, "lon": 121.5, "name": name} }
	for _, one := range []struct {
		setting   Setting
		good, bad []any
	}{
		{Setting{Type: TypeText}, []any{"x", "", nil}, []any{1.0, strings.Repeat("a", maxText+1)}},
		{Setting{Type: TypeText, Required: true}, []any{"x"}, []any{"", nil}},
		{Setting{Type: TypeNumber, Min: &low, Max: &high}, []any{1.0, 5}, []any{0.0, 6.0, "2"}},
		{Setting{Type: TypeSwitch}, []any{true, false}, []any{"yes"}},
		{Setting{Type: TypeChoice, Options: []string{"a", "b"}}, []any{"b"}, []any{"c", 1.0}},
		{Setting{Type: TypePlace}, []any{place(25.0, 121.5), called("Taipei"), called("")}, []any{"Taipei", called(5), called(strings.Repeat("a", 201)), place(91.0, 0.0), place("1", 2.0), place(1.0, nil)}},
		{Setting{Type: TypeCalendar}, []any{map[string]any{"id": "x", "connection_id": 2.0}, map[string]any{}},
			[]any{"x", map[string]any{"id": 1.0}, map[string]any{"connection_id": "2"}}},
		{Setting{Type: TypeEntity, Domain: oneOrMore{"sensor"}}, []any{"sensor.a"}, []any{"light.a", "sensor", "sensor.a/..", []any{"sensor.a"}}},
		{Setting{Type: TypeEntity, Multiple: true, Required: true}, []any{[]any{"sensor.a", "light.b"}},
			[]any{"sensor.a", []any{}, []any{"x"}, many}},
	} {
		for _, value := range one.good {
			assert.NoError(t, one.setting.Check(value), "%s: %v", one.setting.Type, value)
		}
		for _, value := range one.bad {
			assert.Error(t, one.setting.Check(value), "%s: %v", one.setting.Type, value)
		}
	}
}
