// Package widget draws what a frame shows next to its photo. A widget is a
// folder with a manifest (widget.yaml), a page (widget.html) and made-up data
// (sample.json); docs/WIDGETS_DESIGN.md has the whole design.
package widget

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
)

// API is the version of the widget format this server draws.
const API = 1

// The shapes of the spaces a widget can be made for.
const (
	SizeStrip   = "strip"   // the info strip beside or below a photo
	SizeOverlay = "overlay" // on top of a photo
	SizePanel   = "panel"   // the side panel
	SizeCard    = "card"    // a card on a dashboard
	SizePhoto   = "photo"   // the photo of a layout that has one: for core/photo only
)

// Sizes are the known shapes.
var Sizes = []string{SizeStrip, SizeOverlay, SizePanel, SizeCard}

// The types a setting can have.
const (
	TypeText     = "text"
	TypeNumber   = "number"
	TypeSwitch   = "switch"
	TypeChoice   = "choice"
	TypePlace    = "place"    // {lat, lon}, and its name if it was found by that
	TypeCalendar = "calendar" // {id, connection_id}
	// How to write a date, as Go does: "02.01.2006"
	TypeDateFormat = "date_format"
	// An entity ID of Home Assistant, or a list of them with multiple
	TypeEntity = "ha_entity"
	// Where photos come from, as for a frame: {source, connection_id,
	// album_ids, …}. For core/photo only
	TypePhotos = "photos"
)

var settingTypes = []string{TypeText, TypeNumber, TypeSwitch, TypeChoice, TypePlace, TypeCalendar, TypeDateFormat, TypeEntity, TypePhotos}

// Icons are the names a widget can pick its icon from. The web page and the app
// each have a picture for them.
var Icons = []string{
	"bolt", "calendar", "camera", "car", "chart", "checklist", "clock", "day", "gauge", "home", "list", "mail",
	"money", "music", "news", "person", "picture", "plant", "quote", "sport", "star", "train", "video", "water", "weather",
}

// Manifest is a widget.yaml.
type Manifest struct {
	API         int      `yaml:"api" json:"-"`
	ID          string   `yaml:"id" json:"id"`
	Name        string   `yaml:"name" json:"name"`
	Description string   `yaml:"description" json:"description"`
	Version     string   `yaml:"version" json:"version"`
	Sizes       []string `yaml:"sizes" json:"sizes"`
	// Icon is its picture in lists, one of Icons
	Icon string `yaml:"icon" json:"icon,omitempty"`
	// Right: a page with a panel has it at the right of its strip in portrait
	Right bool `yaml:"right" json:"-"`
	// Fills: it takes what room is left, so it is laid out after the others
	Fills bool `yaml:"fills" json:"-"`
	// Color is what its card has until the user picks one, white without
	Color string `yaml:"color" json:"color,omitempty"`
	// Accent names what it draws in --accent or a color of its own, for the
	// user to pick another
	Accent string `yaml:"accent" json:"accent,omitempty"`
	// Edge: it is a picture that fills its card up to the edges
	Edge     bool                `yaml:"edge" json:"edge,omitempty"`
	Settings Settings            `yaml:"settings" json:"settings"`
	Data     map[string]DataSpec `yaml:"data" json:"-"`
}

// Setting is one thing the user can set.
type Setting struct {
	Key      string   `yaml:"-" json:"key"`
	Type     string   `yaml:"type" json:"type"`
	Label    string   `yaml:"label" json:"label"`
	Hint     string   `yaml:"hint" json:"hint,omitempty"`
	Required bool     `yaml:"required" json:"required,omitempty"`
	Default  any      `yaml:"default" json:"default,omitempty"`
	Options  []string `yaml:"options" json:"options,omitempty"`
	Min      *float64 `yaml:"min" json:"min,omitempty"`
	Max      *float64 `yaml:"max" json:"max,omitempty"`
	// Auto, of a number: it is picked from a list, with 0 called Automatic
	Auto bool `yaml:"auto" json:"auto,omitempty"`
	// Sizes it is for, all of the widget's without any. With is the switch that
	// has to be on for it to matter.
	Sizes []string `yaml:"sizes" json:"sizes,omitempty"`
	With  string   `yaml:"with" json:"with,omitempty"`
	// Of an ha_entity: the kinds to pick from, such as sensor (all without
	// one), and whether it can be several
	Domain   oneOrMore `yaml:"domain" json:"domain,omitempty"`
	Multiple bool      `yaml:"multiple" json:"multiple,omitempty"`
}

// OfFrame reports whether a setting is what a frame shows rather than how: it
// is not part of a page, but of its setup for a frame.
func (s *Setting) OfFrame() bool {
	return slices.Contains([]string{TypePhotos, TypePlace, TypeCalendar, TypeEntity}, s.Type)
}

// For reports whether a setting does something in a size.
func (s *Setting) For(size string) bool { return len(s.Sizes) == 0 || slices.Contains(s.Sizes, size) }

// oneOrMore is a list that can be written as its only item.
type oneOrMore []string

// UnmarshalYAML takes both.
func (o *oneOrMore) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*o = oneOrMore{node.Value}
		return nil
	}
	return node.Decode((*[]string)(o))
}

// Settings are in the manifest's order, which is the form's.
type Settings []Setting

// UnmarshalYAML keeps the order of the keys, which a map would lose.
func (s *Settings) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return errors.New("settings must be a list of names, each with its type and label")
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		var one Setting
		if err := decodeStrictly(node.Content[i+1], &one); err != nil {
			return fmt.Errorf("setting %s: %w", node.Content[i].Value, err)
		}
		one.Key = node.Content[i].Value
		*s = append(*s, one)
	}
	return nil
}

func (s Settings) find(key string) *Setting {
	for i := range s {
		if s[i].Key == key {
			return &s[i]
		}
	}
	return nil
}

// DataSpec is one item under data: a source, and what it is asked for. An
// argument starting with $ is the value of that setting.
type DataSpec struct {
	From string
	Args map[string]any
}

// UnmarshalYAML splits from off the arguments.
func (d *DataSpec) UnmarshalYAML(node *yaml.Node) error {
	if err := node.Decode(&d.Args); err != nil {
		return errors.New("must be {from: …} and what the source needs")
	}
	d.From, _ = d.Args["from"].(string)
	delete(d.Args, "from")
	return nil
}

// The data sources in Home Assistant.
const (
	FromState   = "home_assistant.state"
	FromStates  = "home_assistant.states"
	FromHistory = "home_assistant.history"
	FromEvents  = "home_assistant.calendar"
	FromTodo    = "home_assistant.todo"
	FromCamera  = "home_assistant.camera"
)

// FromPhotos is a photo from a source of the user's.
const FromPhotos = "photos"

// sources are the known data sources: the setting type each argument takes.
var sources = map[string]map[string]string{
	FromPhotos:  {"photos": TypePhotos},
	"time":      {"format": TypeDateFormat},
	"photo":     {"format": TypeDateFormat},
	"weather":   {"place": TypePlace},
	"calendar":  {"calendar": TypeCalendar},
	FromState:   {"entity": TypeEntity},
	FromStates:  {"entities": TypeEntity},
	FromHistory: {"entity": TypeEntity, "hours": TypeNumber},
	FromEvents:  {"entity": TypeEntity, "days": TypeNumber},
	FromTodo:    {"entity": TypeEntity},
	FromCamera:  {"entity": TypeEntity},
}

// FromHomeAssistant reports whether a source is one of Home Assistant's.
func FromHomeAssistant(from string) bool { return strings.HasPrefix(from, "home_assistant.") }

// entityDomains are the kinds of entity a source can read, any if not here.
var entityDomains = map[string][]string{
	FromEvents: {"calendar"}, FromTodo: {"todo"}, FromCamera: {"camera", "image"},
}

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9-]*$`)
	keyPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
)

// decodeStrictly refuses keys out does not know, such as a misspelled one
// (yaml.Node.Decode can't).
func decodeStrictly(node *yaml.Node, out any) error {
	raw, err := yaml.Marshal(node)
	if err != nil {
		return err
	}
	return unmarshalStrictly(raw, out)
}

func unmarshalStrictly(raw []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// ParseManifest reads a widget.yaml and tells everything wrong with it.
func ParseManifest(raw []byte) (Manifest, error) {
	var m Manifest
	if err := unmarshalStrictly(raw, &m); err != nil {
		return m, err
	}
	return m, m.validate()
}

func (m *Manifest) validate() error {
	var errs []error
	wrong := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	switch {
	case m.API == 0:
		wrong("api: missing, this server draws %d", API)
	case m.API != API:
		wrong("api: %d is not known, this server draws %d", m.API, API)
	}
	if !idPattern.MatchString(m.ID) {
		wrong("id: %q is not author/name in small letters, digits and dashes", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		wrong("name: missing")
	}
	if !versionPattern.MatchString(m.Version) {
		wrong("version: %q is not a version such as 1.0.0", m.Version)
	}
	if len(m.Sizes) == 0 {
		wrong("sizes: name at least one of %s", strings.Join(Sizes, ", "))
	}
	if m.Color != "" && !slices.Contains(Colors, m.Color) {
		wrong("color: %q is none of %s", m.Color, strings.Join(Colors, ", "))
	}
	if m.Icon != "" && !slices.Contains(Icons, m.Icon) {
		wrong("icon: %q is none of %s", m.Icon, strings.Join(Icons, ", "))
	}
	for _, size := range m.Sizes {
		if !slices.Contains(Sizes, size) && !(size == SizePhoto && m.ID == Photo) {
			wrong("sizes: %q is none of %s", size, strings.Join(Sizes, ", "))
		}
	}
	seen := map[string]bool{}
	for _, s := range m.Settings {
		if !keyPattern.MatchString(s.Key) {
			wrong("setting %q: use small letters, digits and _", s.Key)
		}
		if seen[s.Key] {
			wrong("setting %s: there twice", s.Key)
		}
		seen[s.Key] = true
		if !slices.Contains(settingTypes, s.Type) {
			wrong("setting %s: type %q is none of %s", s.Key, s.Type, strings.Join(settingTypes, ", "))
		}
		if s.Type == TypePhotos && m.ID != Photo {
			wrong("setting %s: only %s can pick photos", s.Key, Photo)
		}
		if strings.TrimSpace(s.Label) == "" {
			wrong("setting %s: label missing", s.Key)
		}
		if (s.Type == TypeChoice) != (len(s.Options) > 0) {
			wrong("setting %s: options go with the type choice, and only with it", s.Key)
		}
		if s.Auto && (s.Type != TypeNumber || s.Min == nil || *s.Min != 0 || s.Max == nil || *s.Max > 50) {
			wrong("setting %s: auto goes with a number from 0 to at most 50", s.Key)
		}
		if !within(s.Sizes, m.Sizes) {
			wrong("setting %s: sizes are some of the widget's, %s", s.Key, strings.Join(m.Sizes, ", "))
		}
		if on := m.Settings.find(s.With); s.With != "" && (on == nil || on.Type != TypeSwitch) {
			wrong("setting %s: with names a setting of the type %s", s.Key, TypeSwitch)
		} else if on != nil && len(on.Sizes) > 0 && (len(s.Sizes) == 0 || !within(s.Sizes, on.Sizes)) {
			wrong("setting %s: it has to be for sizes %s is for", s.Key, s.With)
		}
		if s.Required && (len(s.Sizes) > 0 || s.With != "") {
			wrong("setting %s: one that isn't always asked for can't be required", s.Key)
		}
		if s.Type != TypeEntity && (len(s.Domain) > 0 || s.Multiple) {
			wrong("setting %s: domain and multiple go with the type %s only", s.Key, TypeEntity)
		}
		for _, domain := range s.Domain {
			if !keyPattern.MatchString(domain) {
				wrong("setting %s: %q is not a kind of entity such as sensor", s.Key, domain)
			}
		}
	}
	for _, name := range sortedKeys(m.Data) {
		spec := m.Data[name]
		if !keyPattern.MatchString(name) {
			wrong("data %q: use small letters, digits and _", name)
		}
		args, known := sources[spec.From]
		if !known {
			wrong("data %s: from %q is none of %s", name, spec.From, strings.Join(sortedKeys(sources), ", "))
			continue
		}
		for _, arg := range sortedKeys(spec.Args) {
			want, ok := args[arg]
			if !ok {
				wrong("data %s: %s takes no %s", name, spec.From, arg)
				continue
			}
			ref, isRef := settingRef(spec.Args[arg])
			if !isRef {
				// Places, calendars and entities are the user's to pick, never the author's
				_, isText := spec.Args[arg].(string)
				_, isNumber := number(spec.Args[arg])
				if !(want == TypeDateFormat && isText || want == TypeNumber && isNumber) {
					wrong("data %s: %s must be a setting, such as $%s", name, arg, arg)
				}
				continue
			}
			if s := m.Settings.find(ref); s == nil {
				wrong("data %s: there is no setting %s", name, ref)
			} else if s.Type != want {
				wrong("data %s: %s needs a setting of type %s, %s is %s", name, arg, want, ref, s.Type)
			} else if want == TypeEntity {
				if several := spec.From == FromStates; s.Multiple != several {
					wrong("data %s: %s needs a setting with multiple: %v", name, arg, several)
				}
				if can := entityDomains[spec.From]; can != nil && (len(s.Domain) == 0 || !within(s.Domain, can)) {
					wrong("data %s: the setting %s must have the domain %s", name, ref, strings.Join(can, " or "))
				}
			}
		}
	}
	return errors.Join(errs...)
}

func within(some, all []string) bool {
	for _, one := range some {
		if !slices.Contains(all, one) {
			return false
		}
	}
	return true
}

// number is a number of any of the types YAML and JSON make of one.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// maxText is how long a text setting can be, in letters.
const maxText = 1000

// maxEntities is how many entities one setting can hold.
const maxEntities = 12

// Check tells what is wrong with a value entered for the setting, as JSON
// gives it. Nil and "" are nothing entered.
func (s *Setting) Check(value any) error {
	if value == nil || value == "" {
		if s.Required {
			return fmt.Errorf("%s: missing", s.Label)
		}
		return nil
	}
	wrong := fmt.Errorf("%s: not a %s", s.Label, s.Type)
	switch s.Type {
	case TypeText, TypeDateFormat:
		text, ok := value.(string)
		if !ok {
			return wrong
		}
		if len([]rune(text)) > maxText {
			return fmt.Errorf("%s: longer than %d letters", s.Label, maxText)
		}
	case TypeNumber:
		n, ok := number(value)
		if !ok {
			return wrong
		}
		if s.Min != nil && n < *s.Min || s.Max != nil && n > *s.Max {
			return fmt.Errorf("%s: out of range", s.Label)
		}
	case TypeSwitch:
		if _, ok := value.(bool); !ok {
			return wrong
		}
	case TypeChoice:
		if text, _ := value.(string); !slices.Contains(s.Options, text) {
			return fmt.Errorf("%s: none of %s", s.Label, strings.Join(s.Options, ", "))
		}
	case TypePlace:
		place, _ := value.(map[string]any)
		lat, hasLat := number(place["lat"])
		lon, hasLon := number(place["lon"])
		if !hasLat || !hasLon || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			return fmt.Errorf("%s: not a place", s.Label)
		}
		if name, isText := place["name"].(string); place["name"] != nil && (!isText || len(name) > 200) {
			return fmt.Errorf("%s: not the name of a place", s.Label)
		}
	case TypePhotos:
		picked, _ := value.(map[string]any)
		if source, _ := picked["source"].(string); source == "" {
			return fmt.Errorf("%s: missing", s.Label)
		}
	case TypeCalendar:
		picked, ok := value.(map[string]any)
		if !ok {
			return wrong
		}
		if _, isText := picked["id"].(string); picked["id"] != nil && !isText {
			return wrong
		}
		if _, isNumber := number(picked["connection_id"]); picked["connection_id"] != nil && !isNumber {
			return wrong
		}
	case TypeEntity:
		ids := []any{value}
		if s.Multiple {
			list, ok := value.([]any)
			if !ok {
				return wrong
			}
			if len(list) == 0 && s.Required {
				return fmt.Errorf("%s: missing", s.Label)
			}
			if len(list) > maxEntities {
				return fmt.Errorf("%s: more than %d", s.Label, maxEntities)
			}
			ids = list
		}
		for _, one := range ids {
			id, _ := one.(string)
			if !homeassistant.ValidEntity(id) {
				return fmt.Errorf("%s: not an entity of Home Assistant", s.Label)
			}
			if len(s.Domain) > 0 && !slices.Contains(s.Domain, homeassistant.Domain(id)) {
				return fmt.Errorf("%s: %s is not a %s", s.Label, id, strings.Join(s.Domain, " or "))
			}
		}
	}
	return nil
}

// settingRef is the setting an argument stands for.
func settingRef(arg any) (string, bool) {
	s, _ := arg.(string)
	return strings.CutPrefix(s, "$")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// reads says what a source gives a widget, where that is somebody's own.
var reads = map[string]string{
	"photo":     "When the photo beside it was taken",
	"weather":   "The weather at a place you pick",
	"calendar":  "The events of a calendar you pick",
	FromState:   "Values of Home Assistant that you pick",
	FromStates:  "Values of Home Assistant that you pick",
	FromHistory: "Past values of Home Assistant that you pick",
	FromEvents:  "The events of a calendar in Home Assistant that you pick",
	FromTodo:    "A to-do list in Home Assistant that you pick",
	FromCamera:  "The picture of a camera in Home Assistant that you pick",
}

// Reads tells in words what the widget gets to see, for whoever installs it.
func (m *Manifest) Reads() []string {
	out := []string{}
	for _, name := range sortedKeys(m.Data) {
		if what := reads[m.Data[name].From]; what != "" && !slices.Contains(out, what) {
			out = append(out, what)
		}
	}
	slices.Sort(out)
	return out
}
