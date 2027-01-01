package widget

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// LayoutHTML is a page of its owner's own HTML, with places for widgets:
//
//	<widget type="core/date" format="long"></widget>
//	<placeholder id="left" label="Left card"></placeholder>
//
// What is in a placeholder is chosen on each frame, and so are the page's own
// settings. See skills/photoframe-pages/PAGE_HTML.md.
const LayoutHTML = "html"

var (
	//go:embed markup.css
	markupCSS string
	//go:embed markup.js
	markupJS string
)

// MaxMarkup bounds the HTML of a page, which can have pictures in it.
const MaxMarkup = 512 << 10

const (
	tagWidget      = "widget"
	tagPlaceholder = "placeholder"
)

// Markup is what there is in a page's HTML.
type Markup struct {
	Places   []Place
	Settings Settings
}

// Place is where a widget goes on a page of HTML.
type Place struct {
	ID       string
	Widget   *Widget // What is there; nil if that is left to each frame
	Open     bool    // Each frame can have another widget there
	Label    string  // What an open one is called
	Zone     string  // For the form its widget has
	Color    string
	Text     string // Colors too
	Accent   string
	Scale    float64 // Of its text, 0 for 1
	Settings map[string]any
}

var (
	placeID = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	// What the page's own code may not be: none of it would run or load
	refused = map[string]string{
		"script": "pages can't have scripts: a widget can", "iframe": "pages can't have other pages in them",
		"object": "", "embed": "", "template": "", "frameset": "", "base": "", "noscript": "",
	}
)

func atLine(line int, format string, args ...any) error {
	return fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...))
}

// ParseMarkup finds the places for widgets and the settings in a page's HTML, or
// what is wrong with it.
func ParseMarkup(source string) (Markup, error) {
	found, _, err := parseMarkup(source, false)
	return found, err
}

// parseMarkup can leave out what is wrong with single places, as when a widget
// was there on saving but no longer is: the rest of the page is still good.
// clean is the HTML for parsing: with an end for each place.
func parseMarkup(source string, lenient bool) (found Markup, clean string, err error) {
	none := Markup{}
	if len(source) > MaxMarkup {
		return none, "", fmt.Errorf("the HTML is larger than %d KB", MaxMarkup>>10)
	}
	var out strings.Builder
	tokens := html.NewTokenizer(strings.NewReader(source))
	line, open, opened := 1, 0, "" // The line and the tag of the place being read
	var lines []int
	for {
		kind := tokens.Next()
		raw := string(tokens.Raw())
		if kind == html.ErrorToken {
			if open > 0 {
				return none, "", atLine(open, "this place has no end: close it, as in <widget ...></widget>")
			}
			break
		}
		at := line
		line += strings.Count(raw, "\n")
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			name := ""
			if kind == html.EndTagToken {
				tag, _ := tokens.TagName()
				name = string(tag)
			}
			if name == tagSetting {
				continue
			}
			out.WriteString(raw)
			if kind == html.EndTagToken && open > 0 {
				if name != opened {
					return none, "", atLine(open, "this place has no end before </%s>: close it with </%s>", name, opened)
				}
				open = 0
			}
			continue
		}
		token := tokens.Token()
		if open > 0 {
			return none, "", atLine(open, "this place has no end before line %d: close it, as in <widget ...></widget>", at)
		}
		if token.Data == tagSetting {
			// Not part of the page: nothing of it is seen
			one, err := settingOf(token)
			switch {
			case err == nil && found.Settings.find(one.Key) != nil:
				err = fmt.Errorf("there are two settings with the id %q", one.Key)
			case err == nil && len(found.Settings) == maxPageSettings:
				err = fmt.Errorf("a page has up to %d settings", maxPageSettings)
			}
			if err == nil {
				found.Settings = append(found.Settings, one)
			} else if !lenient {
				return none, "", atLine(at, "%v", err)
			}
			continue
		}
		if why, no := refused[token.Data]; no {
			if why == "" {
				why = "it isn't allowed on a page"
			}
			return none, "", atLine(at, "<%s>: %s", token.Data, why)
		}
		for _, a := range token.Attr {
			if a.Key == "src" && !strings.HasPrefix(strings.TrimSpace(a.Val), "data:") {
				return none, "", atLine(at, "a page can't load files: use a widget for photos, or a data: address")
			}
			if a.Key == "id" && strings.HasPrefix(a.Val, "slot-") {
				return none, "", atLine(at, "an id can't start with slot-")
			}
		}
		if token.Data != tagWidget && token.Data != tagPlaceholder {
			out.WriteString(raw)
			continue
		}
		place, err := placeOf(token)
		if err != nil && !lenient {
			return none, "", atLine(at, "%v", err)
		}
		if place.ID == "" {
			place.ID = unusedID(token, found.Places)
		}
		if slices.ContainsFunc(found.Places, func(p Place) bool { return p.ID == place.ID }) {
			return none, "", atLine(at, "there are two places with the id %q", place.ID)
		}
		found.Places, lines = append(found.Places, place), append(lines, at)
		// As if it were written out in full, also <widget ... />
		setAttr(&token.Attr, "id", place.ID)
		token.Type = html.StartTagToken
		out.WriteString(token.String())
		if open, opened = at, token.Data; kind == html.SelfClosingTagToken {
			open = 0
			out.WriteString("</" + token.Data + ">")
		}
	}
	clean = out.String()
	// Browsers don't keep unknown elements everywhere
	top, err := elements(clean)
	if err != nil {
		return none, "", err
	}
	kept := map[string]bool{}
	for node := range top.Descendants() {
		if isPlace(node) {
			kept[attr(node, "id")] = true
		}
	}
	for i, p := range found.Places {
		if !kept[p.ID] && !lenient {
			return none, "", atLine(lines[i], "there can't be a widget inside this element; in an <svg> it needs a <foreignObject>")
		}
	}
	return found, clean, nil
}

// elements is HTML for the body of a page, under one node.
func elements(source string) (*html.Node, error) {
	nodes, err := html.ParseFragment(strings.NewReader(source), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return nil, err
	}
	top := &html.Node{Type: html.DocumentNode}
	for _, node := range nodes {
		top.AppendChild(node)
	}
	return top, nil
}

func isPlace(node *html.Node) bool {
	return node.Type == html.ElementNode && node.Namespace == "" && (node.Data == tagWidget || node.Data == tagPlaceholder)
}

// unusedID names a place by its widget. It is the same each time the HTML is
// read, so what frames have there stays theirs.
func unusedID(token html.Token, before []Place) string {
	name := "place"
	for _, a := range token.Attr {
		if a.Key == "type" {
			name = a.Val[strings.LastIndex(a.Val, "/")+1:]
		}
	}
	if !placeID.MatchString(name) || len(name) > 24 || strings.HasPrefix(name, "slot-") {
		name = "widget"
	}
	for n := 1; ; n++ {
		id := name
		if n > 1 {
			id = fmt.Sprintf("%s-%d", name, n)
		}
		if !slices.ContainsFunc(before, func(p Place) bool { return p.ID == id }) {
			return id
		}
	}
}

var zonesByForm = map[string]string{"": ZoneCards, SizeCard: ZoneCards, SizeStrip: SizeStrip, SizePanel: SizePanel, SizeOverlay: SizeOverlay}

// placeOf reads the tag of a place.
func placeOf(token html.Token) (Place, error) {
	p := Place{Open: token.Data == tagPlaceholder, Settings: map[string]any{}}
	attrs := map[string]string{}
	for _, a := range token.Attr {
		attrs[a.Key] = a.Val
	}
	p.ID = attrs["id"] // Also when the rest is wrong, for it to stay this one
	if id, given := attrs["type"]; given {
		if p.Widget = Find(id); p.Widget == nil {
			var ids []string
			for _, w := range All() {
				ids = append(ids, w.ID)
			}
			return p, fmt.Errorf("there is no widget %q; there are %s", id, strings.Join(ids, ", "))
		}
	} else if !p.Open {
		return p, errors.New(`a <widget> needs a type, such as type="core/date"`)
	}
	zone, known := zonesByForm[attrs["form"]]
	if !known {
		return p, fmt.Errorf("form is card, strip, panel or overlay, not %q", attrs["form"])
	}
	p.Zone = zone
	if p.Widget != nil && !slices.Contains(p.Widget.Sizes, SizeOf(LayoutHTML, zone)) {
		return p, fmt.Errorf("%s has no form %q; it has %s", p.Widget.ID, SizeOf(LayoutHTML, zone), strings.Join(p.Widget.Sizes, ", "))
	}
	for key, value := range attrs {
		switch key {
		case "type", "form", "class", "style":
		case "id":
			if !placeID.MatchString(value) {
				return p, fmt.Errorf("the id %q has to be up to 32 small letters, digits and -", value)
			}
		case "label":
			if p.Label = strings.TrimSpace(value); len([]rune(p.Label)) > 60 {
				return p, errors.New("the label is longer than 60 letters")
			}
		case "color", "text-color", "accent-color":
			color := strings.ToLower(value)
			if p.Zone != ZoneCards || !isColor(color) {
				return p, fmt.Errorf("%s is for cards, and one of %s or #rrggbb", key, strings.Join(Colors, ", "))
			}
			*map[string]*string{"color": &p.Color, "text-color": &p.Text, "accent-color": &p.Accent}[key] = color
		case "scale":
			scale, err := strconv.ParseFloat(value, 64)
			if err != nil || !(scale >= minScale && scale <= maxScale) {
				return p, fmt.Errorf("scale is how large the text is, from %g to %g, not %q", minScale, maxScale, value)
			}
			p.Scale = scale
		default:
			if strings.HasPrefix(key, "data-") || strings.HasPrefix(key, "aria-") {
				continue
			}
			if err := p.set(key, value); err != nil {
				return p, err
			}
		}
	}
	return p, nil
}

// set takes an attribute as a setting of the widget.
func (p *Place) set(key, value string) error {
	if p.Widget == nil {
		return fmt.Errorf("%s is for a placeholder with a type", key)
	}
	var names []string
	for _, setting := range p.Widget.Settings {
		if setting.Key != key {
			if !setting.OfFrame() {
				names = append(names, setting.Key)
			}
			continue
		}
		if setting.OfFrame() {
			return fmt.Errorf("%s is chosen on each frame that shows the page, not here", key)
		}
		var as any = value
		switch setting.Type {
		case TypeNumber:
			number, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return fmt.Errorf("%s is a number, not %q", key, value)
			}
			as = number
		case TypeSwitch:
			as = value != "false"
		}
		if err := setting.Check(as); err != nil {
			return err
		}
		p.Settings[key] = as
		return nil
	}
	if len(names) == 0 {
		return fmt.Errorf("%s has nothing to set here, such as %s", p.Widget.ID, key)
	}
	return fmt.Errorf("%s has no setting %q; it has %s", p.Widget.ID, key, strings.Join(names, ", "))
}

func attr(node *html.Node, key string) string {
	for _, a := range node.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(attrs *[]html.Attribute, key, value string) {
	for i := range *attrs {
		if (*attrs)[i].Key == key {
			(*attrs)[i].Val = value
			return
		}
	}
	*attrs = append(*attrs, html.Attribute{Key: key, Val: value})
}

// markup is the page's HTML with room for the widgets shown.
func (s *Scene) markup(shown func(i int) bool) (string, error) {
	source := s.HTML
	if s.Layout != LayoutHTML {
		source = s.written(shown)
	} else if _, clean, err := parseMarkup(source, true); err != nil {
		return "", err
	} else {
		source = clean
	}
	top, err := elements(source)
	if err != nil {
		return "", err
	}
	var walk func(node *html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil; {
			next := child.NextSibling
			switch {
			case isPlace(child):
				if !s.fill(child, shown) {
					node.RemoveChild(child)
				}
			case child.Type == html.ElementNode && slices.Contains([]string{"meta", "link", "title"}, child.Data):
				node.RemoveChild(child) // Of a whole document; nothing of it is used
			default:
				if node.Data == "style" && child.Type == html.TextNode {
					child.Data = paints(child.Data)
				}
				for i := range child.Attr {
					if slices.Contains([]string{"style", "fill", "stroke", "stop-color"}, child.Attr[i].Key) {
						child.Attr[i].Val = paints(child.Attr[i].Val)
					}
				}
				walk(child)
			}
			child = next
		}
	}
	walk(top)
	var out strings.Builder
	err = html.Render(&out, top)
	return out.String(), err
}

// fill makes the element of a place ready for its widget, false if there is
// nothing to see there.
func (s *Scene) fill(node *html.Node, shown func(i int) bool) bool {
	id := attr(node, "id")
	style := strings.TrimRight(paints(attr(node, "style")), "; ")
	for node.FirstChild != nil {
		node.RemoveChild(node.FirstChild)
	}
	i := s.at(id)
	// The page's CSS can go by these. Ours have names it can't have put there.
	node.Attr = slices.DeleteFunc(node.Attr, func(a html.Attribute) bool {
		return a.Key != "id" && a.Key != "class" && !strings.HasPrefix(a.Key, "data-") && !strings.HasPrefix(a.Key, "aria-")
	})
	if i == mainPhoto || i >= 0 && s.Items[i].Zone == ZonePhoto {
		s.fillPhoto(node, i, style)
		return true
	}
	if i < 0 {
		label, open := s.Vacant[id]
		if !open || !s.Preview {
			return false
		}
		setAttr(&node.Attr, "is-empty", "")
		setAttr(&node.Attr, "style", style)
		node.AppendChild(&html.Node{Type: html.TextNode, Data: label})
		return true
	}
	if !shown(i) {
		return false
	}
	item := s.Items[i]
	if item.Zone == ZoneCards {
		setAttr(&node.Attr, "is-card", "")
		if (item.Color != "" || s.Layout != LayoutHTML) && !item.Widget.Edge {
			paper, _, _ := s.itemColors(item)
			setAttr(&node.Attr, "is-colored", "")
			style = "background: " + natural(paper) + "; " + style
		}
	}
	setAttr(&node.Attr, "style", style)
	// Not a div, which the page may have rules for
	slot := &html.Node{Type: html.ElementNode, Data: "widget-slot"}
	slot.Attr = []html.Attribute{{Key: "id", Val: fmt.Sprintf("slot-%d", i)}}
	node.AppendChild(slot)
	return true
}

// mainPhoto is the photo of a layout where no item is it.
const mainPhoto = -2

// at is the item whose place has an ID, -1 for none.
func (s *Scene) at(id string) int {
	if s.Layout == LayoutHTML {
		return slices.IndexFunc(s.Items, func(item Item) bool { return item.ID == id })
	}
	// As written has them
	if i, err := strconv.Atoi(strings.TrimPrefix(id, "item-")); err == nil {
		return i
	}
	return mainPhoto
}

// fillPhoto puts the scene's photo in its place.
func (s *Scene) fillPhoto(node *html.Node, item int, style string) {
	picture := func(attrs ...string) {
		img := &html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img}
		img.Attr = []html.Attribute{{Key: "src", Val: "data:image/jpeg;base64," + s.jpeg}}
		for i := 0; i < len(attrs); i += 2 {
			setAttr(&img.Attr, attrs[i], attrs[i+1])
		}
		node.AppendChild(img)
	}
	fit := "cover"
	if s.DisplayMode == "fit" {
		fit = "contain"
		if s.Bars == "" {
			picture("is-blurred", "")
			style = "background: #000; " + style // What its edges fade into
		} else {
			style = "background: " + s.Bars + "; " + style
		}
	}
	picture("style", "object-fit: "+fit+"; object-position: "+s.photoPosition())
	setAttr(&node.Attr, "is-photo", strconv.Itoa(item))
	setAttr(&node.Attr, "style", style)
}

var hexInCSS = regexp.MustCompile(`(?:url\(\s*["']?)?#(?:[0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b`)

// paints has the page's own colors drawn like those of cards, where pure ones
// stand for a panel's inks.
func paints(css string) string {
	var out strings.Builder
	end := 0
	for _, at := range hexInCSS.FindAllStringIndex(css, -1) {
		out.WriteString(css[end:at[0]])
		end = at[1]
		color := strings.ToLower(css[at[0]:at[1]])
		// #bed { is a selector, url(#bed) an element
		if next := strings.IndexAny(css[end:], ";{}"); color[0] != '#' || next >= 0 && css[end+next] == '{' {
			out.WriteString(css[at[0]:at[1]])
			continue
		}
		if len(color) == 4 {
			color = fmt.Sprintf("#%c%c%c%c%c%c", color[1], color[1], color[2], color[2], color[3], color[3])
		}
		if named := pure[color]; named == "" {
			out.WriteString(color)
		} else if named == White {
			out.WriteString("#fff")
		} else {
			out.WriteString(natural("#" + string([]byte{color[1], color[3], color[5]})))
		}
	}
	out.WriteString(css[end:])
	return out.String()
}
