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
)

// API is the version of the widget format this server draws.
const API = 1

// The shapes of the spaces a widget can be made for.
const (
	SizeStrip   = "strip"   // the info strip beside or below a photo
	SizeOverlay = "overlay" // on top of a photo
	SizePanel   = "panel"   // the side panel
)

// Sizes are the known shapes.
var Sizes = []string{SizeStrip, SizeOverlay, SizePanel}

// The types a setting can have.
const (
	TypeText     = "text"
	TypeNumber   = "number"
	TypeSwitch   = "switch"
	TypeChoice   = "choice"
	TypePlace    = "place"    // {lat, lon}
	TypeCalendar = "calendar" // {id, connection_id}
)

var settingTypes = []string{TypeText, TypeNumber, TypeSwitch, TypeChoice, TypePlace, TypeCalendar}

// Manifest is a widget.yaml.
type Manifest struct {
	API         int      `yaml:"api"`
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Version     string   `yaml:"version"`
	Sizes       []string `yaml:"sizes"`
	// Fills: it takes what room is left, so it is laid out after the others
	Fills    bool                `yaml:"fills"`
	Settings Settings            `yaml:"settings"`
	Data     map[string]DataSpec `yaml:"data"`
}

// Setting is one thing the user can set.
type Setting struct {
	Key      string   `yaml:"-"`
	Type     string   `yaml:"type"`
	Label    string   `yaml:"label"`
	Required bool     `yaml:"required"`
	Default  any      `yaml:"default"`
	Options  []string `yaml:"options"`
	Min      *float64 `yaml:"min"`
	Max      *float64 `yaml:"max"`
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

// sources are the known data sources: the setting type each argument takes.
var sources = map[string]map[string]string{
	"time":     {"format": TypeText},
	"photo":    {"format": TypeText},
	"weather":  {"place": TypePlace},
	"calendar": {"calendar": TypeCalendar},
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
	for _, size := range m.Sizes {
		if !slices.Contains(Sizes, size) {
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
		if strings.TrimSpace(s.Label) == "" {
			wrong("setting %s: label missing", s.Key)
		}
		if (s.Type == TypeChoice) != (len(s.Options) > 0) {
			wrong("setting %s: options go with the type choice, and only with it", s.Key)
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
				// Places and calendars are the user's to pick, never the author's
				if _, isText := spec.Args[arg].(string); want != TypeText || !isText {
					wrong("data %s: %s must be a setting, such as $%s", name, arg, arg)
				}
				continue
			}
			if s := m.Settings.find(ref); s == nil {
				wrong("data %s: there is no setting %s", name, ref)
			} else if s.Type != want {
				wrong("data %s: %s needs a setting of type %s, %s is %s", name, arg, want, ref, s.Type)
			}
		}
	}
	return errors.Join(errs...)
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
