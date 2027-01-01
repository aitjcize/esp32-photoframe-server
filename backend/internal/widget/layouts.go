package widget

import (
	"fmt"
	"html"
	"slices"
	"strings"
)

// The layouts are HTML like anyone's own: what is written here is what "Edit as
// HTML" gives, and what is drawn.

// MarkupOf is a page of one of the other layouts as HTML, to go on from.
func MarkupOf(page Page) string {
	all := func(int) bool { return true }
	of := func(w, h int) board {
		s := Scene{Page: page, Width: w, Height: h}
		g, items := s.grid(all)
		return board{g, items}
	}
	return page.settingTags() + write(page, all, func(item int) string {
		one, out := page.Items[item], ""
		if one.ID != "" {
			out = fmt.Sprintf(` id=%q`, one.ID)
		}
		if one.Zone == ZoneCards && !one.Widget.Edge {
			out += fmt.Sprintf(` color=%q`, one.color())
		}
		if one.Text != "" {
			out += fmt.Sprintf(` text-color=%q`, one.Text)
		}
		if one.Accent != "" {
			out += fmt.Sprintf(` accent-color=%q`, one.Accent)
		}
		for _, setting := range one.Widget.Settings {
			if !setting.For(SizeOf(page.Layout, one.Zone)) || setting.With != "" && one.values()[setting.With] != true {
				continue // Of no use there
			}
			if value, set := one.Settings[setting.Key]; set && !setting.OfFrame() && value != nil && value != "" {
				out += fmt.Sprintf(` %s="%s"`, setting.Key, html.EscapeString(fmt.Sprint(value)))
			}
		}
		return out
	}, of(800, 480), of(480, 800))
}

// written is the page for the scene, with only those shown.
func (s *Scene) written(shown func(i int) bool) string {
	g, items := s.grid(shown)
	return write(s.Page, func(i int) bool { return s.Items[i].Zone == ZonePhoto || shown(i) },
		func(item int) string { return fmt.Sprintf(` id="item-%d"`, item) }, board{g, items})
}

// board is where the cards are, and which items those are.
type board struct {
	grid
	items []int
}

// write is a page's HTML. attrs are what a widget has besides its type, class
// and form. The second board is for portrait, if it has another.
func write(page Page, shown func(i int) bool, attrs func(item int) string, boards ...board) string {
	var out strings.Builder
	line := func(depth int, format string, args ...any) {
		fmt.Fprintf(&out, strings.Repeat("  ", depth)+format+"\n", args...)
	}
	put := func(depth, item int, class string) {
		one := page.Items[item]
		if class != "" {
			class = fmt.Sprintf(" class=%q", class)
		}
		form := ""
		if one.Zone != ZonePhoto && one.Zone != ZoneCards {
			form = fmt.Sprintf(" form=%q", SizeOf(page.Layout, one.Zone))
		}
		line(depth, `<widget type=%q%s%s%s></widget>`, one.Widget.ID, class, form, attrs(item))
	}
	in := func(zone string) (items []int) {
		for i, item := range page.Items {
			if item.Zone == zone && shown(i) {
				items = append(items, i)
			}
		}
		return items
	}
	zone := func(depth int, tag string, items []int) {
		if len(items) == 0 {
			return
		}
		line(depth, "<%s>", tag)
		for _, i := range items {
			put(depth+1, i, "")
		}
		line(depth, "</%s>", strings.Fields(tag)[0])
	}
	heading := func(depth int, tag string) {
		if start, end := in(ZoneStart), in(ZoneEnd); len(start)+len(end) > 0 {
			line(depth, "<%s>", tag)
			zone(depth+1, "div", start)
			zone(depth+1, `div class="end"`, end)
			line(depth, "</%s>", tag)
		}
	}
	photo := func() {
		photos := in(ZonePhoto)
		for _, i := range photos {
			put(1, i, "photo")
		}
		if len(photos) == 0 {
			line(1, `<widget type=%q class="photo"></widget>`, Photo)
		}
	}

	line(0, "<style>")
	switch page.Layout {
	case LayoutDashboard:
		out.WriteString(cardsCSS)
		name := func(n int) string { return string(rune('a' + n)) }
		for i, b := range boards {
			if i > 0 && slices.Equal(b.Cells, boards[0].Cells) {
				continue
			}
			areas := make([]string, 0, b.Rows)
			for row := range b.Rows {
				cells := slices.Repeat([]string{"."}, b.Cols)
				for n, c := range b.Cells {
					for col := range c.Cols {
						if row >= c.Row && row < c.Row+c.Rows {
							cells[c.Col+col] = name(n)
						}
					}
				}
				areas = append(areas, fmt.Sprintf("%q", strings.Join(cells, " ")))
			}
			if i == 0 {
				line(1, "section { grid-template-areas: %s; }", strings.Join(areas, " "))
			} else {
				line(1, "@media (orientation: portrait) {")
				line(2, "section { grid-template-areas: %s; }", strings.Join(areas, " "))
				line(1, "}")
			}
		}
		for n := range boards[0].items {
			line(1, ".%s { grid-area: %s; }", name(n), name(n))
		}
		line(0, "</style>\n<main>")
		heading(1, "header")
		line(1, "<section>")
		for n, i := range boards[0].items {
			put(2, i, name(n))
		}
		line(1, "</section>")
	case LayoutOverlay:
		out.WriteString(overlayCSS)
		line(0, "</style>\n<main>")
		photo()
		heading(1, "footer")
	default:
		if page.Layout == LayoutPanel {
			out.WriteString(panelCSS)
		} else {
			out.WriteString(stripCSS)
		}
		line(0, "</style>\n<main>")
		photo()
		line(1, "<aside>")
		heading(2, "header")
		if body := in(ZoneBody); len(body) > 0 {
			line(2, "<hr>")
			zone(2, "section", body)
		}
		line(1, "</aside>")
	}
	line(0, "</main>")
	return out.String()
}

// A photo and a side panel of one size. In portrait, what is in the panel
// shares the room that is left.
const panelCSS = `  main { display: flex; height: 100vh; }
  .photo { flex: 0 0 80%; }
  aside {
    flex: 1; min-width: 0; min-height: 0; overflow: hidden;
    display: flex; flex-direction: column; justify-content: center;
    padding: calc(var(--padding) * 1.2);
  }
  header div { display: grid; gap: calc(var(--gap) / 2); }
  hr { border: 0; border-top: 1px solid var(--black); margin: calc(var(--gap) * 1.2) 0 var(--gap); }
  aside:not(:has(section > *)) hr { display: none; }
  @media (orientation: portrait) {
    main { flex-direction: column; }
    aside { padding: var(--padding); }
    header div { display: flex; justify-content: space-between; align-items: center; }
    header { margin-bottom: var(--gap); }
    hr, hr + section { margin-top: auto; }
  }
`

// A photo and a strip as large as its text, up to a limit
const stripCSS = `  main { display: flex; height: 100vh; }
  .photo { flex: 1; min-width: 0; min-height: 0; }
  aside {
    flex: none; max-width: 25%; overflow: hidden;
    display: flex; flex-direction: column; justify-content: center;
    padding: var(--padding);
  }
  header { display: flex; justify-content: space-between; align-items: center; margin-bottom: var(--gap); }
  hr { border: 0; border-top: 1px solid var(--black); margin: var(--gap) 0; }
  aside:not(:has(section > *)) hr { display: none; }
  @media (orientation: portrait) {
    main { flex-direction: column; }
    aside { max-width: none; max-height: 20%; }
  }
`

// Text over the bottom of a photo, which gets darker there
const overlayCSS = `  main { position: relative; height: 100vh; }
  .photo { position: absolute; inset: 0; }
  footer {
    position: absolute; inset: auto 0 0;
    display: flex; justify-content: space-between; align-items: flex-end;
    gap: var(--overlay-padding); padding: var(--overlay-padding);
    padding-top: calc(var(--overlay-padding) * 4);
    --dark: 1;
    background: linear-gradient(
      rgb(0 0 0 / 0), rgb(0 0 0 / calc(0.35 * var(--dark))) 30%,
      rgb(0 0 0 / calc(0.43 * var(--dark))) 60%, rgb(0 0 0 / calc(0.55 * var(--dark)))
    );
  }
  [data-backdrop="None"] footer { --dark: 0; }
  [data-backdrop="Light"] footer { --dark: 0.5; }
  [data-backdrop="Strong"] footer { --dark: 1.5; }
  footer:not(:has(widget, placeholder)) { display: none; }
  footer div { display: flex; flex-direction: column; gap: calc(var(--overlay-gap) / 2); min-width: 0; }
  .end { align-items: flex-end; margin-left: auto; }
`

// A heading and cards
const cardsCSS = `  main { display: flex; flex-direction: column; height: 100vh; padding: var(--padding); }
  header { display: flex; justify-content: space-between; align-items: center; margin-bottom: var(--gap); }
  header:not(:has(widget, placeholder)) { display: none; }
  .end { margin-left: auto; }
  section {
    flex: 1; min-height: 0; display: grid; gap: var(--gap);
    grid-auto-columns: minmax(0, 1fr); grid-auto-rows: minmax(0, 1fr);
  }
  section > * { border-radius: var(--radius); overflow: hidden; }
`
