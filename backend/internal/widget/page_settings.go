package widget

import (
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"

	htmltoken "golang.org/x/net/html"
)

// A page can have settings of its own. In its HTML they are written as
//
//	<setting id="backdrop" type="choice" label="Backdrop" options="None, Light" default="Light"></setting>
//
// and its CSS goes by what is chosen: [data-backdrop="Light"]. The HTML has what
// a frame starts with.

const tagSetting = "setting"

const maxPageSettings = 12

// layoutSettings are those of the layouts that aren't their owner's HTML.
var layoutSettings = map[string]Settings{
	LayoutOverlay: {{
		Key: "backdrop", Type: TypeChoice, Label: "Backdrop behind the text",
		Hint:    "Without one, text can be hard to read on a bright photo",
		Options: []string{"None", "Light", "Medium", "Strong"}, Default: "Medium",
	}},
}

// PageSettings are the settings a page has of its own.
func PageSettings(layout, source string) Settings {
	if layout != LayoutHTML {
		return layoutSettings[layout]
	}
	if !strings.Contains(strings.ToLower(source), "<"+tagSetting) {
		return nil
	}
	page, _, err := parseMarkup(source, true)
	if err != nil {
		return nil
	}
	return page.Settings
}

// choices are what is chosen for the page's own settings, or else what it
// starts with: the HTML can have changed since.
func (p *Page) choices() map[string]any {
	out := map[string]any{}
	for _, s := range PageSettings(p.Layout, p.HTML) {
		out[s.Key] = s.Default
		if value := p.Settings[s.Key]; value != nil && s.Check(value) == nil {
			out[s.Key] = value
		}
	}
	return out
}

// dataAttributes are the choices for the page's CSS. A switch that is off has
// none.
func (p *Page) dataAttributes() string {
	var out strings.Builder
	chosen := p.choices()
	for _, key := range sortedKeys(chosen) {
		switch value := chosen[key].(type) {
		case string:
			fmt.Fprintf(&out, ` data-%s="%s"`, key, html.EscapeString(value))
		case bool:
			if value {
				fmt.Fprintf(&out, ` data-%s=""`, key)
			}
		}
	}
	return out.String()
}

// settingTags are the page's settings as HTML, starting with what is chosen.
func (p *Page) settingTags() string {
	var out strings.Builder
	chosen := p.choices()
	for _, s := range PageSettings(p.Layout, p.HTML) {
		fmt.Fprintf(&out, "<setting\n  id=%q\n  type=%q\n  label=\"%s\"\n", s.Key, s.Type, html.EscapeString(s.Label))
		if s.Hint != "" {
			fmt.Fprintf(&out, "  hint=\"%s\"\n", html.EscapeString(s.Hint))
		}
		if len(s.Options) > 0 {
			fmt.Fprintf(&out, "  options=\"%s\"\n", html.EscapeString(strings.Join(s.Options, ", ")))
		}
		fmt.Fprintf(&out, "  default=\"%s\"\n></setting>\n", html.EscapeString(fmt.Sprint(chosen[s.Key])))
	}
	return out.String()
}

// settingOf reads the tag of a setting.
func settingOf(token htmltoken.Token) (Setting, error) {
	s := Setting{}
	start, given := "", false
	for _, a := range token.Attr {
		value := strings.TrimSpace(a.Val)
		switch a.Key {
		case "id":
			s.Key = value
		case "type":
			s.Type = value
		case "label":
			s.Label = value
		case "hint":
			s.Hint = value
		case "options":
			for _, one := range strings.Split(value, ",") {
				if one = strings.TrimSpace(one); one != "" {
					s.Options = append(s.Options, one)
				}
			}
		case "default":
			start, given = value, true
		default:
			return s, fmt.Errorf("a <setting> has id, type, label, hint, options and default, not %q", a.Key)
		}
	}
	if !placeID.MatchString(s.Key) {
		return s, errors.New("a <setting> needs an id of up to 32 small letters, digits and -")
	}
	if s.Label == "" || len([]rune(s.Label)) > 60 || len([]rune(s.Hint)) > 200 {
		return s, fmt.Errorf("the setting %s needs a label of up to 60 letters, and a hint can have 200", s.Key)
	}
	switch s.Type {
	case TypeChoice:
		sorted := slices.Sorted(slices.Values(s.Options))
		if len(sorted) < 2 || len(sorted) > 20 || len(slices.Compact(sorted)) < len(s.Options) {
			return s, fmt.Errorf(`the setting %s needs 2 to 20 different options, as in options="Small, Large"`, s.Key)
		}
		if start == "" {
			start = s.Options[0]
		}
		s.Default = start
	case TypeSwitch:
		if len(s.Options) > 0 || given && start != "true" && start != "false" {
			return s, fmt.Errorf(`the setting %s is a switch: its default is "true" or "false", and it has no options`, s.Key)
		}
		s.Default = start == "true"
	default:
		return s, fmt.Errorf("the type of the setting %s is %s or %s, not %q", s.Key, TypeChoice, TypeSwitch, s.Type)
	}
	return s, s.Check(s.Default)
}
