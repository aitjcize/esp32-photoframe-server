// Package widgetcmd is the command for people, agents and CI who make widgets:
//
//	photoframe-server widget check [--json] <folder>
//	photoframe-server widget preview [--out <folder>] <folder>
package widgetcmd

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

const usage = `Usage:
  widget check [--json] <folder>            find mistakes in a widget
  widget preview [--out <folder>] <folder>  draw it as it looks on e-paper
`

// Run runs the command and returns its exit code: 1 for a widget with
// mistakes, 2 for a wrong call.
func Run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(errOut, usage)
		return 2
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprint(errOut, usage) }
	asJSON, to := false, ""
	switch args[0] {
	case "check":
		flags.BoolVar(&asJSON, "json", false, "")
	case "preview":
		flags.StringVar(&to, "out", "", "")
	default:
		flags.Usage()
		return 2
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 1 {
		if err == nil {
			flags.Usage()
		}
		return 2
	}
	folder := flags.Arg(0)

	// The server's log is of no use here
	before := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(before)

	w, err := widget.Load(os.DirFS(folder))
	if args[0] == "check" {
		return report(w, check(w, err), asJSON, out)
	}
	if err != nil {
		return report(w, check(w, err), false, out)
	}
	if to == "" {
		to = filepath.Join(folder, "preview")
	}
	if err := preview(w, to, out); err != nil {
		fmt.Fprintf(errOut, "error: %v\n", err)
		return 1
	}
	return 0
}

// Problem is something wrong with a widget.
type Problem struct {
	Where   string `json:"where"`
	Message string `json:"message"`
}

func report(w *widget.Widget, problems []Problem, asJSON bool, out io.Writer) int {
	code := 0
	if len(problems) > 0 {
		code = 1
	}
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		_ = encoder.Encode(map[string]any{"id": w.ID, "ok": code == 0, "problems": problems})
		return code
	}
	for _, p := range problems {
		fmt.Fprintf(out, "%s: %s\n", p.Where, p.Message)
	}
	if code == 0 {
		fmt.Fprintf(out, "%s %s is fine\n", w.ID, w.Version)
	}
	return code
}

// panel is a kind of e-paper a widget is drawn for.
type panel struct {
	name          string
	width, height int
	colors        service.ColorModel
}

var panels = []panel{
	{"six-colors-7in", 800, 480, service.ColorPalette},
	{"six-colors-13in", 1600, 1200, service.ColorPalette},
	{"four-colors-4in", 400, 300, service.ColorFourInks},
	{"four-grays-7in", 800, 480, service.ColorModel(4)},
}

// view is a widget in one of its sizes on a panel, hung one way.
type view struct {
	size, hung    string
	panel         panel
	width, height int
}

func (v view) String() string {
	return fmt.Sprintf("%s, %s, %s", v.size, v.panel.name, v.hung)
}

func views(w *widget.Widget) []view {
	var out []view
	for _, size := range w.Sizes {
		if size == widget.SizePhoto {
			continue // It is not drawn, but the photo itself
		}
		for _, p := range panels {
			out = append(out, view{size, "landscape", p, p.width, p.height}, view{size, "portrait", p, p.height, p.width})
		}
	}
	return out
}

// places are where a widget of each size is drawn alone.
var places = map[string]struct{ layout, zone string }{
	widget.SizeStrip:   {widget.LayoutStrip, widget.ZoneBody},
	widget.SizeOverlay: {widget.LayoutOverlay, widget.ZoneStart},
	widget.SizePanel:   {widget.LayoutPanel, widget.ZoneBody},
	widget.SizeCard:    {widget.LayoutDashboard, widget.ZoneCards},
}

// cards are the shapes a card is drawn in, on one dashboard.
var cards = []string{"", "", widget.CardWide}

func draw(p *widget.Painter, w *widget.Widget, v view, noData bool) (image.Image, []widget.Drawn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	at := places[v.size]
	shapes := []string{""}
	if v.size == widget.SizeCard {
		shapes = cards
	}
	var items []widget.Item
	for _, card := range shapes {
		items = append(items, widget.Item{Zone: at.zone, Card: card, Widget: w, Sample: !noData, NoData: noData})
	}
	res, err := p.Paint(ctx, widget.Scene{
		Page:  widget.Page{Layout: at.layout, Items: items},
		Width: v.width, Height: v.height, Photo: widget.SamplePhoto(), Inks: v.panel.colors.Inks(),
		// Always the same, so that pictures can be compared
		Now: time.Date(2026, 12, 31, 9, 30, 0, 0, time.UTC),
	})
	if err != nil {
		return nil, nil, err
	}
	return res.Image, res.Items, nil
}

// painter draws a widget of whoever runs this. Next to a server's data it keeps
// to the server's rules.
func painter() *widget.Painter {
	private := serversFiles(os.Getenv, os.Stat)
	p := widget.NewPainter(private...)
	p.Unguarded = len(private) == 0
	return p
}

// serversFiles are the data of a server that is here, in the places main has.
func serversFiles(env func(string) string, stat func(string) (os.FileInfo, error)) []string {
	var found []string
	for _, one := range [][2]string{{"DB_PATH", "esp32-photoframe/photoframe.db"}, {"DATA_DIR", "esp32-photoframe/data"}} {
		name := env(one[0])
		if name == "" {
			name = one[1]
		}
		if _, err := stat(name); !os.IsNotExist(err) {
			found = append(found, name)
		}
	}
	return found
}

// check draws a widget everywhere it can be, with and without its data.
// loading is what was wrong with its files.
func check(w *widget.Widget, loading error) []Problem {
	problems := []Problem{}
	if loading != nil {
		for _, line := range strings.Split(loading.Error(), "\n") {
			problems = append(problems, Problem{"files", line})
		}
		return problems
	}
	p := painter()
	defer p.Close()
	all := views(w)
	found := make([][]string, len(all)+1)
	forEach(len(found), func(i int) {
		noData := i == len(all)
		v := all[min(i, len(all)-1)]
		_, all, err := draw(p, w, v, noData)
		if err != nil {
			found[i] = []string{err.Error()}
			return
		}
		add := func(message string) {
			if !slices.Contains(found[i], message) {
				found[i] = append(found[i], message)
			}
		}
		for _, drawn := range all {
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
				add(fmt.Sprintf("does not fit: %q", drawn.Text))
			}
		}
	})
	for i, messages := range found {
		where := "without its data"
		if i < len(all) {
			where = all[i].String()
		}
		for _, message := range messages {
			problems = append(problems, Problem{where, message})
		}
	}
	return problems
}

// preview writes a widget in every view as the panel shows it, in the panel's
// own colors.
func preview(w *widget.Widget, to string, out io.Writer) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	p := painter()
	defer p.Close()
	processor := service.NewProcessorService()
	all := views(w)
	errs := make([]error, len(all))
	forEach(len(all), func(i int) {
		v := all[i]
		img, all, err := draw(p, w, v, false)
		for _, drawn := range all {
			if err == nil {
				err = drawn.Err
			}
		}
		if err != nil {
			errs[i] = err
			return
		}
		// As a frame is sent it
		options := processor.MapProcessingSettings(nil, nil, v.panel.colors)
		if v.size == widget.SizeCard {
			options = processor.MapFlatSettings(nil, v.panel.colors)
		}
		options["dimension"] = fmt.Sprintf("%dx%d", v.width, v.height)
		options["format"] = "png"
		options["use-perceived-output"] = ""
		shown, _, err := processor.ProcessImage(img, options)
		if err != nil {
			errs[i] = fmt.Errorf("epaper-image-convert: %w", err)
			return
		}
		errs[i] = os.WriteFile(filepath.Join(to, name(v)), shown, 0o644)
	})
	for i, v := range all {
		if errs[i] != nil {
			return fmt.Errorf("%s: %w", v, errs[i])
		}
		fmt.Fprintln(out, filepath.Join(to, name(v)))
	}
	return nil
}

func name(v view) string { return fmt.Sprintf("%s_%s_%s.png", v.size, v.panel.name, v.hung) }

// forEach runs do for 0 to n-1, a few at a time.
func forEach(n int, do func(i int)) {
	slots := make(chan struct{}, 4)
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
