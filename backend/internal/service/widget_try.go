package service

import (
	"context"
	"fmt"
	"image"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// WidgetPanel is a kind of e-paper a widget is tried on.
type WidgetPanel struct {
	Name          string
	Width, Height int
	Colors        ColorModel
}

// WidgetPanels are the kinds there are, as far as a widget can tell.
var WidgetPanels = []WidgetPanel{
	{"six-colors-7in", 800, 480, ColorPalette},
	{"six-colors-13in", 1600, 1200, ColorPalette},
	{"four-colors-4in", 400, 300, ColorFourInks},
	{"four-grays-7in", 800, 480, ColorModel(4)},
}

// WidgetView is a widget in one of its sizes on a panel, hung one way.
type WidgetView struct {
	Size, Hung    string
	Panel         WidgetPanel
	Width, Height int
}

func (v WidgetView) String() string {
	return fmt.Sprintf("%s, %s, %s", v.Size, v.Panel.Name, v.Hung)
}

// FileName is for its picture.
func (v WidgetView) FileName() string {
	return fmt.Sprintf("%s_%s_%s.png", v.Size, v.Panel.Name, v.Hung)
}

// WidgetViews are all there are of a widget.
func WidgetViews(w *widget.Widget, panels []WidgetPanel) []WidgetView {
	var out []WidgetView
	for _, size := range w.Sizes {
		if size == widget.SizePhoto {
			continue // It is not drawn, but the photo itself
		}
		for _, p := range panels {
			out = append(out, WidgetView{size, "landscape", p, p.Width, p.Height}, WidgetView{size, "portrait", p, p.Height, p.Width})
		}
	}
	return out
}

// WidgetProblem is something wrong with a widget.
type WidgetProblem struct {
	Where   string `json:"where"`
	Message string `json:"message"`
}

func drawWidget(ctx context.Context, p *widget.Painter, w *widget.Widget, v WidgetView, noData bool) (image.Image, []widget.Drawn, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	res, err := p.Paint(ctx, widget.SampleScene(w, v.Size, v.Width, v.Height, v.Panel.Colors.Inks(), noData))
	if err != nil {
		return nil, nil, err
	}
	return res.Image, res.Items, nil
}

// CheckWidget draws a widget everywhere it can be, with and without its data,
// and tells what is wrong there. Of the pictures of wanted, show gets each as a
// PNG in the panel's own colors. atOnce is how many it draws at a time.
func CheckWidget(ctx context.Context, p *widget.Painter, w *widget.Widget, atOnce int, wanted func(WidgetView) bool, show func(i int, v WidgetView, png []byte) error) ([]WidgetProblem, error) {
	all := WidgetViews(w, WidgetPanels)
	if len(all) == 0 {
		return []WidgetProblem{}, nil
	}
	found, failed := make([][]string, len(all)+1), make([]error, len(all)+1)
	forEachFew(len(found), atOnce, func(i int) {
		if failed[i] = ctx.Err(); failed[i] != nil {
			return
		}
		noData := i == len(all)
		v := all[min(i, len(all)-1)]
		img, items, err := drawWidget(ctx, p, w, v, noData)
		if err != nil {
			found[i] = []string{err.Error()}
			failed[i] = ctx.Err()
			return
		}
		found[i] = widgetProblems(items, noData)
		if !noData && wanted != nil && wanted(v) {
			if failed[i] = showWidget(img, v, func(png []byte) error { return show(i, v, png) }); failed[i] != nil {
				failed[i] = fmt.Errorf("%s: %w", v, failed[i])
			}
		}
	})
	for _, err := range failed {
		if err != nil {
			return nil, err
		}
	}
	problems := []WidgetProblem{}
	everywhere := func(message string) bool {
		return !slices.ContainsFunc(found[:len(all)], func(one []string) bool { return !slices.Contains(one, message) })
	}
	for i, messages := range found {
		where := "without its data"
		if i < len(all) {
			where = all[i].String()
		}
		for _, message := range messages {
			one := WidgetProblem{Where: where, Message: message}
			if everywhere(message) {
				if i > 0 {
					continue // Said once
				}
				one.Where = "everywhere"
			}
			problems = append(problems, one)
		}
	}
	return problems, nil
}

func widgetProblems(items []widget.Drawn, noData bool) (out []string) {
	add := func(message string) {
		if !slices.Contains(out, message) {
			out = append(out, message)
		}
	}
	for _, drawn := range items {
		if drawn.Err != nil {
			add(drawn.Err.Error())
			continue
		}
		for _, problem := range drawn.Problems {
			add(problem)
		}
		if noData {
			continue // Showing nothing is fine
		}
		if drawn.Empty {
			add("shows nothing with the data in sample.json")
		}
		if drawn.Cut {
			add(fmt.Sprintf("does not fit: it has %s pixels and takes %s: %q", drawn.Room, drawn.Takes, drawn.Text))
		}
	}
	return out
}

// TriedWidget is what an author gets to see of a widget.
type TriedWidget struct {
	Problems []WidgetProblem `json:"problems"`
	Pictures []WidgetShot    `json:"pictures"`
}

// WidgetShot is a widget as a panel shows it.
type WidgetShot struct {
	Name  string `json:"name"` // Of a file for it
	Image []byte `json:"image"`
}

// TryWidget checks a widget and makes the pictures that are wanted. It is a lot
// of work, so there is one at a time, which draws one thing at a time: a frame
// that wants its picture meanwhile gets it.
func (p *PagePainter) TryWidget(ctx context.Context, w *widget.Widget, wanted func(WidgetView) bool) (*TriedWidget, error) {
	select {
	case p.trying <- struct{}{}:
		defer func() { <-p.trying }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	shots := make([]*WidgetShot, len(WidgetViews(w, WidgetPanels)))
	problems, err := CheckWidget(ctx, p.painter, w, 1, wanted, func(i int, v WidgetView, png []byte) error {
		shots[i] = &WidgetShot{v.FileName(), png}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := &TriedWidget{Problems: problems, Pictures: []WidgetShot{}}
	for _, shot := range shots {
		if shot != nil {
			out.Pictures = append(out.Pictures, *shot)
		}
	}
	return out, nil
}

// FileProblems are those of a widget that can't be drawn yet.
func FileProblems(err error) []WidgetProblem {
	out := []WidgetProblem{}
	for _, line := range strings.Split(err.Error(), "\n") {
		out = append(out, WidgetProblem{Where: "files", Message: line})
	}
	return out
}

// showWidget makes a picture as a frame is sent it.
func showWidget(img image.Image, v WidgetView, done func(png []byte) error) error {
	processor := NewProcessorService()
	options := processor.MapPageSettings(nil, nil, v.Panel.Colors)
	options["dimension"] = fmt.Sprintf("%dx%d", v.Width, v.Height)
	options["format"] = "png"
	options["use-perceived-output"] = ""
	shown, _, err := processor.ProcessImage(img, options)
	if err != nil {
		return fmt.Errorf("epaper-image-convert: %w", err)
	}
	return done(shown)
}

// forEachFew runs do for 0 to n-1, atOnce at a time.
func forEachFew(n, atOnce int, do func(i int)) {
	slots := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			do(i)
		}()
	}
	wg.Wait()
}
