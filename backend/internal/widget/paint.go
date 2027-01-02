package widget

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

var (
	//go:embed base.css
	baseCSS string
	//go:embed markup.html
	markupHTML string
	//go:embed widget_page.html
	widgetHTML string
	//go:embed widget.js
	widgetJS string

	markupTemplate = template.Must(template.New("markup").Parse(markupHTML))
	widgetTemplate = template.Must(template.New("widget").Parse(widgetHTML))
)

// A frame gives up on a picture that hasn't started after 30 s.
const (
	dataLimit = 10 * time.Second
	// A whole picture, also for those who wait longer than a frame
	pictureLimit = time.Minute
	// Each step of a widget. Ours may be slow on a slow machine.
	coreLimit   = 15 * time.Second
	widgetLimit = 3 * time.Second
	// What others' widgets may take together: until they are ready, and for
	// being put in their places
	readyLimit = 8 * time.Second
	layLimit   = 5 * time.Second
	// How many of a page's widgets are worked on at once
	atOnce = 4
)

// ours: it ships with the server, whatever others call themselves
func (w *Widget) ours() bool { return w.shipped }

// reserved: it has a name only ours can have
func (w *Widget) reserved() bool { return strings.HasPrefix(w.ID, "core/") }

// Painter draws pages.
type Painter struct {
	browser *browser
	font    string // Where a page gets the icons from, for its src: in CSS
	memo    memo   // Of previews
	// limit is how long a step of a widget may take
	limit func(w *Widget) time.Duration
	// For others' together: see readyLimit and layLimit
	readyIn, layIn time.Duration
	// Unguarded has other people's widgets drawn in any browser, for who works
	// on one on a computer without a server's data
	Unguarded bool
}

// NewPainter loads the icon font: MATERIAL_SYMBOLS_FONT if set (make dev),
// else the Docker image's.
//
// Other people's widgets are drawn only where the browser can't get at the
// private files and folders, those of the server's data.
func NewPainter(private ...string) *Painter {
	p := &Painter{
		browser: newBrowser(private), font: fontSource(fontPaths(os.Getenv("MATERIAL_SYMBOLS_FONT")), installedFont),
		readyIn: readyLimit, layIn: layLimit,
	}
	if p.font == "" {
		log.Printf("Warning: could not read Material Symbols font from any known path (weather icons will degrade to text)")
	}
	p.limit = func(w *Widget) time.Duration {
		if w.ours() {
			return coreLimit
		}
		return widgetLimit
	}
	return p
}

// Close shuts the browser down.
func (p *Painter) Close() { p.browser.Close() }

func fontPaths(override string) []string {
	paths := []string{
		"/usr/share/fonts/material/MaterialSymbolsOutlined.ttf",
		"/usr/share/fonts/material/MaterialSymbolsOutlined[FILL,GRAD,opsz,wght].ttf",
	}
	if override != "" {
		paths = append([]string{override}, paths...)
	}
	return paths
}

// fontSource is the first readable font for src: in CSS, or "". Installed, as
// in the Docker image, it goes by its name: sending it takes 150 ms per widget.
func fontSource(paths []string, installed func(path string) string) string {
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		log.Printf("Loaded Material Symbols font from %s (%d bytes)", path, len(data))
		if name := installed(path); name != "" {
			return fmt.Sprintf("local(%q)", name)
		}
		return "url(data:font/ttf;base64," + base64.StdEncoding.EncodeToString(data) + ") format('truetype')"
	}
	return ""
}

// installedFont is the full name by which Chrome finds the font in a file, ""
// if it doesn't.
func installedFont(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	list, err := exec.CommandContext(ctx, "fc-list", "--format", "%{file}\t%{fullname[0]}\n").Output()
	if err != nil {
		return ""
	}
	return fontNamed(string(list), path)
}

// fontNamed finds the font of a file in fc-list's answer.
func fontNamed(list, path string) string {
	for line := range strings.Lines(list) {
		if file, name, _ := strings.Cut(strings.TrimSpace(line), "\t"); file == path && plainName.MatchString(name) {
			return name
		}
	}
	return ""
}

var plainName = regexp.MustCompile(`^[\w -]+$`)

// Result is a page drawn.
type Result struct {
	Image image.Image
	Items []Drawn // As in the page
}

// Drawn tells how a widget came out.
type Drawn struct {
	Err      error    // Not on the picture, because of this
	Empty    bool     // Not on the picture: it had nothing to show
	Text     string   // The text it shows
	Dropped  int      // [data-drop] elements left out for want of room
	Cut      bool     // Part of it is outside its space
	Room     Size     // What it had of that
	Takes    Size     // What it needs
	Problems []string // Errors in its code, and what it wasn't allowed to do

	noData bool // Some of it could not be fetched
}

// Size is in pixels.
type Size struct{ Width, Height int }

func (s Size) String() string { return fmt.Sprintf("%dx%d", s.Width, s.Height) }

// Paint draws the scene. A widget that fails is left out.
func (p *Painter) Paint(ctx context.Context, scene Scene) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, pictureLimit)
	defer cancel()
	scene.SendPhoto = true
	page, items, done, err := p.compose(ctx, &scene)
	if err != nil {
		return Result{}, err
	}
	defer done()
	shot, err := page.Screenshot(false, &proto.PageCaptureScreenshot{
		Format: proto.PageCaptureScreenshotFormatPng, OptimizeForSpeed: true,
		Clip: &proto.PageViewport{Width: float64(scene.Width), Height: float64(scene.Height), Scale: 1},
	})
	if err != nil {
		return Result{}, fmt.Errorf("failed to take screenshot: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(shot))
	if err != nil {
		return Result{}, fmt.Errorf("failed to decode screenshot: %w", err)
	}
	return Result{Image: img, Items: items}, nil
}

// PreviewHTML is the scene as a page for a browser to show at its width ×
// height. The widgets in it are pictures, so none of their code runs there. It
// has no photo without SendPhoto: each one's address is
// "data:image/jpeg;base64,", for the browser to put one there. The scene's only
// decides where cover crops it.
func (p *Painter) PreviewHTML(ctx context.Context, scene Scene) (string, error) {
	if len(scene.Items) == 0 {
		if err := scene.Check(); err != nil {
			return "", err
		}
		return scene.html(func(int) bool { return true })
	}
	ctx, cancel := context.WithTimeout(ctx, pictureLimit)
	defer cancel()
	page, _, done, err := p.compose(ctx, &scene)
	if err != nil {
		return "", err
	}
	defer done()
	html, err := page.HTML()
	if err != nil {
		return "", fmt.Errorf("failed to read the page: %w", err)
	}
	return "<!DOCTYPE html>\n" + html, nil
}

// PreviewJPEG is the scene as a picture, with where its items are. It is not
// whole if a widget was left out or got no data.
func (p *Painter) PreviewJPEG(ctx context.Context, scene Scene) (shot []byte, boxes []Box, whole bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, pictureLimit)
	defer cancel()
	scene.SendPhoto, scene.Preview = true, true
	page, items, done, err := p.compose(ctx, &scene)
	if err != nil {
		return nil, nil, false, err
	}
	defer done()
	if boxes, err = boxesOn(page); err != nil {
		return nil, nil, false, err
	}
	if scene.Layout != LayoutHTML {
		boxes = slices.DeleteFunc(boxes, func(b Box) bool { return b.Item < 0 })
	}
	for i := range boxes {
		if scene.Layout != LayoutHTML {
			boxes[i].ID = "" // Only for where it is
		}
		if boxes[i].Item >= 0 {
			item := items[boxes[i].Item]
			boxes[i].Text, boxes[i].Cut = item.Text, item.Cut
		}
	}
	if scene.Gray {
		// Photos too, and any other color of the page
		if _, err := page.Eval(`() => document.documentElement.style.setProperty("filter", "grayscale(1)", "important")`); err != nil {
			return nil, nil, false, err
		}
	}
	quality := 88
	shot, err = page.Screenshot(false, &proto.PageCaptureScreenshot{
		Format: proto.PageCaptureScreenshotFormatJpeg, Quality: &quality,
		Clip: &proto.PageViewport{Width: float64(scene.Width), Height: float64(scene.Height), Scale: 1},
	})
	if err != nil {
		return nil, nil, false, fmt.Errorf("failed to take screenshot: %w", err)
	}
	whole = !slices.ContainsFunc(items, func(d Drawn) bool { return d.Err != nil || d.noData })
	return shot, boxes, whole, nil
}

// Boxes is where the items of a scene go, without drawing it.
func (p *Painter) Boxes(ctx context.Context, scene Scene) ([]Box, error) {
	ctx, cancel := context.WithTimeout(ctx, pictureLimit)
	defer cancel()
	page, _, done, err := p.compose(ctx, &scene)
	if err != nil {
		return nil, err
	}
	defer done()
	return boxesOn(page)
}

func boxesOn(page *rod.Page) ([]Box, error) {
	boxes := []Box{}
	if err := call(page, markupJS, "boxes", &boxes); err != nil {
		return nil, fmt.Errorf("failed to read the page: %w", err)
	}
	return boxes, nil
}

// Box is where an item is on the page, in px.
type Box struct {
	Item   int     `json:"item"`         // -1 for a place in HTML without one
	ID     string  `json:"id,omitempty"` // Of a place in HTML
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Text   string  `json:"text"` // What it says
	// It doesn't fit there: part of it is left out
	Cut bool `json:"cut,omitempty"`
}

// html is the page before its widgets are put on it, with room for those shown.
func (s *Scene) html(shown func(i int) bool) (string, error) {
	if s.SendPhoto && s.Photo != nil && HasPhoto(s.Layout) {
		var err error
		if s.jpeg, err = JPEGOf(s.Photo); err != nil {
			return "", fmt.Errorf("failed to encode photo: %w", err)
		}
	}
	body, err := s.markup(shown)
	if err != nil {
		return "", err
	}
	colors := append(colors(), [2]string{"black", "#000"})
	for i := range colors {
		colors[i][1] = natural(colors[i][1])
	}
	colors = append(colors, [2]string{"white", "#fff"}, [2]string{Orange, orange})
	var out strings.Builder
	err = markupTemplate.Execute(&out, map[string]any{
		"Chosen": s.dataAttributes(), "CSS": markupCSS, "Width": s.Width, "Height": s.Height,
		"Variables": append(append(s.textSizes(false, 1), s.overlaySizes()...), colors...), "Body": body,
	})
	return out.String(), err
}

// widgetPage is the page a widget is drawn on.
func (p *Painter) widgetPage(s *Scene, item Item, data map[string]any) (string, error) {
	settings := item.values()
	for _, setting := range item.Widget.Settings {
		// For the data only. A calendar's id is an email address.
		switch setting.Type {
		case TypePlace, TypeCalendar, TypeEntity, TypePhotos:
			delete(settings, setting.Key)
		}
	}
	// Marshal escapes <, so nothing in it ends the script
	given, err := json.Marshal(map[string]any{
		"settings": settings,
		"data":     data,
		"size": map[string]any{
			"name": SizeOf(s.Layout, item.Zone), "small": s.small(), "portrait": s.portrait(),
			"width": s.Width, "height": s.Height,
		},
		"time": map[string]string{"now": s.Now.Format(time.RFC3339), "zone": s.Now.Location().String()},
	})
	if err != nil {
		return "", err
	}
	font := ""
	if strings.Contains(item.Widget.HTML, "icon") {
		font = p.font
	}
	var out strings.Builder
	err = widgetTemplate.Execute(&out, map[string]any{
		"CSS": baseCSS, "Font": font, "Sizes": s.variables(item),
		"Card": item.Zone == ZoneCards, "Given": string(given), "HTML": item.Widget.HTML,
	})
	return out.String(), err
}

type span struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// measured takes the size a widget's page reports, which can be anything.
func (d *drawing) measured(got span, s *Scene) {
	most := float64(4 * s.Width)
	d.span = span{Min: between(0, got.Min, most), Max: between(0, got.Max, most)}
	d.Empty = d.span.Max <= 0
}

func between(least, value, most float64) float64 { return math.Max(least, math.Min(value, most)) }

// told takes a widget's own words, which can be any number of them.
func (d *drawing) told(text string, problems []string) {
	const most = 1000
	cut := func(s string) string {
		if letters := []rune(s); len(letters) > most {
			return string(letters[:most]) + "…"
		}
		return s
	}
	d.Text, d.Problems = cut(text), nil
	for _, problem := range problems[:min(len(problems), 20)] {
		d.Problems = append(d.Problems, cut(problem))
	}
}

type place struct{ X, Y, Width, Height, Right, Bottom float64 }

// drawing is a widget on its page.
type drawing struct {
	Drawn
	widget *Widget
	card   bool // As large as its card, whatever it shows
	html   string
	ctx    context.Context // For how long it may be worked on
	open   func() (*rod.Page, error)
	page   *rod.Page // Once something has to be asked of it
	limit  time.Duration
	span   span
	free   func()

	// Nil to ask it each time
	memo *memo
	key  string
	// What it was asked so far
	steps []string
}

// script runs one of the functions of js, and is the JSON of what it returns.
func script(js, function string, args ...any) (string, error) {
	params, err := json.Marshal(append([]any{}, args...))
	return fmt.Sprintf(`async () => JSON.stringify(await %s.%s(...%s) ?? null)`,
		strings.TrimRight(js, "; \t\r\n"), function, params), err // A formatter ends it with a semicolon
}

// run is what a step answers on a page.
func run(page *rod.Page, step string) ([]byte, error) {
	res, err := page.Eval(step)
	if err != nil {
		return nil, err
	}
	return []byte(res.Value.Str()), nil
}

// call runs one of the functions of js on a page.
func call(page *rod.Page, js, function string, out any, args ...any) error {
	step, err := script(js, function, args...)
	if err != nil {
		return err
	}
	said, err := run(page, step)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(said, out)
}

func (d *drawing) call(function string, out any, args ...any) error {
	step, err := script(widgetJS, function, args...)
	if err != nil {
		return err
	}
	said, err := d.ask(step, func(page *rod.Page) ([]byte, error) { return run(page, step) })
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(said, out)
}

// ask is what the widget answered to the same steps before, or else does this
// one. Once its page is open it does each: the next ones build on it.
func (d *drawing) ask(step string, do func(*rod.Page) ([]byte, error)) ([]byte, error) {
	if d.memo != nil {
		d.key = after(d.key, step)
		if d.page == nil {
			if said, ok := d.memo.get(d.key); ok {
				d.steps = append(d.steps, step)
				return said, nil
			}
		}
	}
	if err := d.start(); err != nil {
		return nil, err
	}
	var said []byte
	err := d.timed(func(page *rod.Page) (err error) { said, err = do(page); return })
	if err == nil && d.memo != nil {
		d.memo.add(d.key, said)
	}
	return said, err
}

func (d *drawing) timed(do func(*rod.Page) error) error {
	page := d.page.Context(d.ctx).Timeout(d.limit)
	defer page.CancelTimeout()
	return do(page)
}

// start opens its page, and brings it to where the steps remembered left it.
func (d *drawing) start() (err error) {
	if d.page != nil {
		return nil
	}
	if d.page, err = d.open(); err != nil {
		return err
	}
	// From here on it is the widget's own time
	if err := d.timed(func(page *rod.Page) error { return page.SetDocumentContent(d.html) }); err != nil {
		return err
	}
	for _, step := range d.steps {
		if err := d.timed(func(page *rod.Page) error { _, err := run(page, step); return err }); err != nil {
			return err
		}
	}
	return nil
}

// fail leaves it out: the others are drawn without it
func (d *drawing) fail(err error) {
	if errors.Is(err, context.DeadlineExceeded) {
		err = fmt.Errorf("not ready after %v", d.limit)
	}
	log.Printf("widget %s: left out: %v", d.widget.ID, err)
	d.Err, d.span = err, span{}
}

// each runs do for all that are still in, at the same time.
func each(drawings []*drawing, do func(i int, d *drawing) error) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, atOnce)
	for i, d := range drawings {
		if d.Err != nil || d.Empty {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if err := do(i, d); err != nil {
				d.fail(err)
			}
		}()
	}
	wg.Wait()
}

// compose returns the page with everything in its place. Call done after.
func (p *Painter) compose(ctx context.Context, s *Scene) (*rod.Page, []Drawn, func(), error) {
	if err := s.Check(); err != nil {
		return nil, nil, nil, err
	}
	dataCtx, cancel := context.WithTimeout(ctx, dataLimit)
	data := s.allData(dataCtx)
	cancel()

	select {
	case p.browser.scenes <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, nil, ctx.Err()
	}
	chrome, leave, err := p.browser.use()
	if err != nil {
		<-p.browser.scenes
		return nil, nil, nil, fmt.Errorf("renderer not available: %w", err)
	}
	// The page and our own widgets share a session: each takes a while to open
	openOurs, closeOurs, err := chrome.pages(ctx)
	if err != nil {
		leave()
		<-p.browser.scenes
		return nil, nil, nil, err
	}
	drawings := make([]*drawing, len(s.Items))
	for i, item := range s.Items {
		drawings[i] = &drawing{widget: item.Widget, card: item.Zone == ZoneCards, limit: p.limit(item.Widget), free: func() {}}
		// The photo is part of the layout
		drawings[i].Empty = item.Zone == ZonePhoto
	}
	// At the same time: one that is stuck takes a while
	freeAll := sync.OnceFunc(func() {
		var wg sync.WaitGroup
		for _, d := range drawings {
			wg.Add(1)
			go func() { defer wg.Done(); d.free() }()
		}
		wg.Wait()
	})
	defer freeAll()
	// Its pages are closed before another picture gets its turn
	done := func() {
		freeAll()
		closeOurs(s.Preview)
		if s.Preview {
			p.browser.previewing()
		}
		leave()
		<-p.browser.scenes
	}
	othersCtx, cancelOthers := context.WithTimeout(ctx, p.readyIn)
	defer cancelOthers()
	each(drawings, func(i int, d *drawing) error {
		if chrome.open != nil && !d.widget.ours() && !p.Unguarded {
			return fmt.Errorf("not drawn, since this server can't keep other people's widgets from its data: %w", chrome.open)
		}
		html, err := p.widgetPage(s, s.Items[i], data[i])
		if err != nil {
			return err
		}
		until := ctx
		if !d.widget.ours() {
			until = othersCtx
		}
		if until.Err() != nil {
			return fmt.Errorf("no time left after the other widgets")
		}
		d.html, d.ctx = html, until
		d.open = func() (*rod.Page, error) {
			if d.widget.ours() {
				return openOurs(s.Width, s.Height)
			}
			alone, closeAlone, err := session(ctx, chrome.rod)
			if err != nil {
				return nil, err
			}
			d.free = closeAlone
			return open(alone, s.Width, s.Height)
		}
		if s.Preview {
			d.memo, d.key = &p.memo, after(fmt.Sprint(s.Width, s.Height), html)
		}
		var ready struct {
			span
			Problems []string
		}
		if err := d.call("ready", &ready); err != nil {
			return err
		}
		d.measured(ready.span, s)
		d.told("", ready.Problems)
		return nil
	})

	html, err := s.html(func(i int) bool { return drawings[i].Err == nil && !drawings[i].Empty })
	if err != nil {
		done()
		return nil, nil, nil, err
	}
	host, err := openOurs(s.Width, s.Height)
	if err != nil {
		done()
		return nil, nil, nil, err
	}
	if err := host.SetDocumentContent(html); err != nil {
		done()
		return nil, nil, nil, fmt.Errorf("failed to set page content: %w", err)
	}
	layCtx, cancelLay := context.WithTimeout(ctx, p.layIn)
	defer cancelLay()
	for _, d := range drawings {
		if d.ctx = layCtx; d.widget.ours() {
			d.ctx = ctx
		}
	}
	if err := s.lay(host, drawings); err != nil {
		done()
		return nil, nil, nil, fmt.Errorf("failed to lay out the page: %w", err)
	}
	drawn := make([]Drawn, len(drawings))
	for i, d := range drawings {
		drawn[i] = d.Drawn
		for _, value := range data[i] {
			drawn[i].noData = drawn[i].noData || isFailed(value)
		}
	}
	return host, drawn, done, nil
}

// lay puts the widgets in their places on the host page.
func (s *Scene) lay(host *rod.Page, drawings []*drawing) error {
	onHost := func(function string, out any, args ...any) error {
		return call(host, markupJS, function, out, args...)
	}
	// Again while something changed that the others' places depend on
	for pass := 0; ; pass++ {
		sizes := map[string]span{}
		for i, d := range drawings {
			sizes[fmt.Sprint(i)] = d.span
		}
		places := map[string]place{}
		if err := onHost("widths", &places, sizes); err != nil {
			return err
		}
		again := make([]bool, len(drawings))
		heights := make([]float64, len(drawings))
		fit := func(i int, d *drawing, room float64) error {
			var got struct {
				Height  float64
				Dropped int
			}
			err := d.call("fit", &got, places[fmt.Sprint(i)].Width, room)
			heights[i] = between(0, got.Height, float64(s.Height))
			d.Dropped += got.Dropped
			// Dropping something in a card changes nothing around it
			again[i] = got.Dropped > 0 && !d.card || err != nil
			return err
		}
		each(drawings, func(i int, d *drawing) error {
			if d.widget.Fills || d.card {
				return nil
			}
			return fit(i, d, float64(s.Height))
		})
		for i, d := range drawings {
			if d.Err == nil && !d.Empty && !d.widget.Fills && !d.card {
				if err := onHost("height", nil, i, heights[i]); err != nil {
					return err
				}
			}
		}
		for i, d := range drawings {
			if d.Err != nil || d.Empty || !d.widget.Fills || d.card {
				continue
			}
			var room float64
			if err := onHost("room", &room, i); err != nil {
				return err
			}
			if err := fit(i, d, room); err != nil {
				d.fail(err)
				continue
			}
			if err := onHost("height", nil, i, math.Min(heights[i], math.Max(room, 0))); err != nil {
				return err
			}
		}
		// The cards share what the heading leaves, each the same
		cards := map[string]place{}
		if err := onHost("places", &cards); err != nil {
			return err
		}
		each(drawings, func(i int, d *drawing) error {
			if !d.card {
				return nil
			}
			return fit(i, d, cards[fmt.Sprint(i)].Height)
		})
		changed := false
		for i := range again {
			changed = changed || again[i]
		}
		if !changed || pass == 3 {
			break
		}
		each(drawings, func(_ int, d *drawing) error {
			var got span
			if err := d.call("widths", &got); err != nil {
				return err
			}
			d.measured(got, s)
			return nil
		})
	}

	places := map[string]place{}
	if err := onHost("settle", &places); err != nil {
		return err
	}
	type picture struct {
		Item int    `json:"item"`
		X    int    `json:"x"`
		Y    int    `json:"y"`
		Type string `json:"type"`
		Data []byte `json:"data"`
		Text string `json:"text"`
	}
	pictures := make([]*picture, len(drawings))
	each(drawings, func(i int, d *drawing) error {
		at := places[fmt.Sprint(i)]
		x, y := math.Floor(at.X), math.Floor(at.Y)
		var got struct {
			Width, Height float64
			Text          string
			Problems      []string
		}
		if err := d.call("place", &got, at.X-x, at.Y-y); err != nil {
			return err
		}
		d.told(got.Text, got.Problems)
		// Letters may reach a little past their line, so that isn't counted
		const slack = 0.15
		wide, high := math.Max(at.Width, got.Width), math.Max(at.Height, got.Height)
		if !d.widget.ours() {
			// Not over its neighbors
			little := math.Min(slack*at.Height, float64(s.Height)/100)
			wide, high = math.Min(wide, at.Width+little), math.Min(high, at.Height+little)
		}
		// And not past what it lies on
		width := math.Min(math.Ceil(at.X-x+wide), math.Floor(at.Right)-x)
		height := math.Min(math.Ceil(at.Y-y+high), math.Floor(at.Bottom)-y)
		d.Cut = got.Width > at.Width+1 || got.Height > at.Height*(1+slack)+1 ||
			at.X+at.Width > at.Right+1 || at.Y+at.Height > at.Bottom+1
		d.Room = Size{max(0, int(math.Min(at.Width, at.Right-at.X))), max(0, int(math.Min(at.Height, at.Bottom-at.Y)))}
		d.Takes = Size{int(at.Width), int(at.Height)}
		if got.Width > at.Width+1 {
			d.Takes.Width = int(math.Ceil(got.Width))
		}
		if got.Height > at.Height*(1+slack)+1 {
			d.Takes.Height = int(math.Ceil(got.Height))
		}
		if width < 1 || height < 1 {
			d.Cut = true
			return nil
		}
		shot, err := d.shoot(width, height)
		if err != nil {
			return err
		}
		pictures[i] = &picture{Item: i, X: int(x), Y: int(y), Type: http.DetectContentType(shot), Data: shot, Text: d.Text}
		return nil
	})
	shown := []*picture{}
	for _, one := range pictures {
		if one != nil {
			shown = append(shown, one)
		}
	}
	return onHost("show", nil, shown)
}

// shoot is the widget as a PNG, see-through where it draws nothing. A photo
// has no such places, and is a JPEG in a preview: that is there much sooner.
func (d *drawing) shoot(width, height float64) ([]byte, error) {
	as := proto.PageCaptureScreenshot{
		// Packed tightly a photo takes twice as long
		Format: proto.PageCaptureScreenshotFormatPng, OptimizeForSpeed: true,
		Clip: &proto.PageViewport{Width: width, Height: height, Scale: 1},
	}
	behind := proto.DOMRGBA{R: 255, G: 255, B: 255, A: new(float64)}
	if d.memo != nil && d.widget.ID == Photo {
		quality := 92
		as.Format, as.Quality, behind.A = proto.PageCaptureScreenshotFormatJpeg, &quality, nil
	}
	// The last step: nothing else is asked after it
	return d.ask(fmt.Sprintf("picture %v %v", width, height), func(page *rod.Page) ([]byte, error) {
		if err := (proto.EmulationSetDefaultBackgroundColorOverride{Color: &behind}).Call(page); err != nil {
			return nil, err
		}
		return page.Screenshot(false, &as)
	})
}
