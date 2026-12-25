package service

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/faces"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/gcalendar"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// DisplayProfile contains physical display info for DPI-aware text sizing.
type DisplayProfile struct {
	WidthMM  float64
	HeightMM float64
}

// Known display profiles indexed by native resolution "WxH"
var displayProfiles = map[string]DisplayProfile{
	"800x480":   {WidthMM: 160.0, HeightMM: 96.0},
	"480x800":   {WidthMM: 96.0, HeightMM: 160.0},
	"1200x1600": {WidthMM: 202.8, HeightMM: 270.4},
	"1600x1200": {WidthMM: 270.4, HeightMM: 202.8},
}

// RenderOptions contains all data needed to render a layout.
type RenderOptions struct {
	Layout      string // "photo_info", "photo_overlay", "side_panel"
	DisplayMode string // "cover" or "fit"
	// Bars is the color around a photo shown whole, in place of its blurred copy
	Bars          string
	Width         int // Logical pixel width
	Height        int // Logical pixel height
	NativeWidth   int // Physical panel width (for DPI calc)
	NativeHeight  int // Physical panel height (for DPI calc)
	Photo         image.Image
	ShowDate      bool
	ShowPhotoDate bool
	PhotoDate     *time.Time // Original photo creation date
	// PhotoDateLocal: PhotoDate is a local wall-clock time, shown without
	// timezone conversion.
	PhotoDateLocal bool
	ShowWeather    bool
	Weather        *weather.CurrentWeather
	ShowCalendar   bool
	Events         []gcalendar.Event
	MaxEvents      int    // events to show; 0 = the layout's default
	Timezone       string // IANA timezone e.g. "Asia/Taipei" for date formatting
	DateFormat     string // Go time format string, empty = default "Mon, Jan 02"
}

const browserIdleTimeout = 1 * time.Minute

// RendererService renders HTML layout templates to images using headless Chrome.
// Chrome is launched lazily on first render and shut down after 1 minute of
// inactivity to save memory.
type RendererService struct {
	browser    *rod.Browser
	tmpl       *template.Template
	fontBase64 string
	mu         sync.Mutex
	idleTimer  *time.Timer
}

func NewRendererService() (*RendererService, error) {
	funcMap := template.FuncMap{
		"formatEventTime": gcalendar.FormatEventTime,
		"nextEvent":       gcalendar.GetNextEvent,
		"limitEvents":     limitEvents,
		"mul":             mul,
		"isPortrait": func(w, h int) bool {
			return h > w
		},
		"isSmallScreen": func(w, h int) bool {
			total := w * h
			return total < 500000
		},
	}

	tmpl, err := template.New("layout").Funcs(funcMap).Parse(layoutTemplate)
	if err != nil {
		return nil, fmt.Errorf("failed to parse layout template: %w", err)
	}

	fontBase64 := loadFontBase64(materialFontPaths(os.Getenv("MATERIAL_SYMBOLS_FONT")))
	if fontBase64 == "" {
		log.Printf("Warning: could not read Material Symbols font from any known path (weather icons will degrade to text)")
	}

	return &RendererService{tmpl: tmpl, fontBase64: fontBase64}, nil
}

// materialFontPaths lists where to look for the Material Symbols font: the
// MATERIAL_SYMBOLS_FONT path if set (make dev), then the Docker image's paths.
func materialFontPaths(override string) []string {
	paths := []string{
		"/usr/share/fonts/material/MaterialSymbolsOutlined.ttf",
		"/usr/share/fonts/material/MaterialSymbolsOutlined[FILL,GRAD,opsz,wght].ttf",
	}
	if override != "" {
		paths = append([]string{override}, paths...)
	}
	return paths
}

// loadFontBase64 returns the first readable font, base64-encoded for
// embedding in the overlay HTML, or "" if none can be read.
func loadFontBase64(paths []string) string {
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err == nil {
			log.Printf("Loaded Material Symbols font from %s (%d bytes)", path, len(data))
			return base64.StdEncoding.EncodeToString(data)
		}
	}
	return ""
}

// launchBrowser starts headless Chrome. Must be called with s.mu held.
func (s *RendererService) launchBrowser() error {
	log.Println("Launching headless Chrome for renderer...")
	path, found := launcher.LookPath()
	if !found {
		return fmt.Errorf("chromium/chrome not found")
	}

	u, err := launcher.New().Bin(path).
		Headless(true).
		Set("no-sandbox", "").
		Set("disable-gpu", "").
		Set("disable-dev-shm-usage", "").
		Launch()
	if err != nil {
		return fmt.Errorf("failed to launch browser: %w", err)
	}

	browser := rod.New().ControlURL(u)
	if err := browser.Connect(); err != nil {
		return fmt.Errorf("failed to connect to browser: %w", err)
	}

	s.browser = browser
	log.Println("Headless Chrome launched successfully")
	return nil
}

// closeBrowser shuts down Chrome. Must be called with s.mu held.
func (s *RendererService) closeBrowser() {
	if s.browser != nil {
		log.Println("Closing idle headless Chrome to free memory")
		s.browser.Close()
		s.browser = nil
	}
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
}

// resetIdleTimer resets the idle shutdown timer. Must be called with s.mu held.
func (s *RendererService) resetIdleTimer() {
	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}
	s.idleTimer = time.AfterFunc(browserIdleTimeout, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closeBrowser()
	})
}

// ensureBrowser launches Chrome if not running, and resets the idle timer.
func (s *RendererService) ensureBrowser() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.browser == nil {
		if err := s.launchBrowser(); err != nil {
			return err
		}
	}
	s.resetIdleTimer()
	return nil
}

func (s *RendererService) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeBrowser()
}

// Render renders the given options to an image.
func (s *RendererService) Render(opts RenderOptions) (image.Image, error) {
	if err := s.ensureBrowser(); err != nil {
		return nil, fmt.Errorf("renderer not available: %w", err)
	}

	// Encode photo as base64 JPEG
	photoBase64, err := imageToBase64(opts.Photo)
	if err != nil {
		return nil, fmt.Errorf("failed to encode photo: %w", err)
	}

	html, err := s.layoutHTML(opts, photoBase64)
	if err != nil {
		return nil, err
	}
	return s.screenshot(html, opts.Width, opts.Height)
}

// PreviewHTML is the layout of opts as a page of its own, for a browser to
// show at opts.Width × opts.Height. It has no photo: each one's address is
// "data:image/jpeg;base64,", for the browser to put one there. opts.Photo only
// decides where cover crops it.
func (s *RendererService) PreviewHTML(opts RenderOptions) (string, error) {
	html, err := s.layoutHTML(opts, "")
	if err != nil {
		return "", err
	}
	fit := "<script>document.fonts.ready.then(" + dropOverflowingEventsJS + ")</script>\n</body>"
	return strings.Replace(html, "</body>", fit, 1), nil
}

func (s *RendererService) layoutHTML(opts RenderOptions, photoBase64 string) (string, error) {
	// Calculate DPI-aware sizes
	dpmm := calcDPMM(opts.Width, opts.Height, opts.NativeWidth, opts.NativeHeight)

	maxEvents := resolveMaxEvents(opts.MaxEvents, opts.Layout, opts.Width, opts.Height)

	// Compute the photo area ratio based on layout
	photoRatio := calcPhotoRatio(opts.Layout, opts.Width, opts.Height)

	// Determine next event for overlay display.
	// For overlay layout on small screens, skip all-day events.
	var nextEvent *gcalendar.Event
	if opts.ShowCalendar && len(opts.Events) > 0 {
		filteredForNext := filterEventsForLayout(opts.Layout, opts.Events, maxEvents)
		if len(filteredForNext) > 0 {
			nextEvent = gcalendar.GetNextEvent(filteredForNext)
		}
	}

	displayMode := opts.DisplayMode
	if displayMode == "" {
		displayMode = "cover"
	}

	// Viewport-relative base unit with dampened scaling for large screens.
	// Uses power-law: baseUnit = 4.8 * (minDim/480)^0.62
	// At 800x480:    baseUnit = 4.8  (reference)
	// At 1200x1600:  baseUnit ≈ 8.5
	minDim := opts.Width
	if opts.Height < minDim {
		minDim = opts.Height
	}
	baseUnit := 4.8 * math.Pow(float64(minDim)/480.0, 0.62)

	// Use device timezone for date formatting if available.
	now := time.Now()
	if opts.Timezone != "" {
		if loc, err := time.LoadLocation(opts.Timezone); err == nil {
			now = now.In(loc)
		}
	}

	// Compute photo date string if enabled and available
	var photoDateStr string
	showPhotoDate := opts.ShowPhotoDate && opts.PhotoDate != nil
	if showPhotoDate {
		photoDateStr = formatPhotoDate(*opts.PhotoDate, opts.PhotoDateLocal, opts.Timezone, opts.DateFormat)
	}

	data := templateData{
		Layout:        opts.Layout,
		DisplayMode:   displayMode,
		PhotoPosition: photoPosition(opts),
		Bars:          opts.Bars,
		Width:         opts.Width,
		Height:        opts.Height,
		PhotoBase64:   photoBase64,
		FontBase64:    s.fontBase64,
		DPMM:          dpmm,
		BaseUnit:      baseUnit,
		ShowDate:      opts.ShowDate,
		DateStr:       now.Format(dateFormat(opts.DateFormat)),
		DateStrLong:   now.Format("Monday, January 02, 2006"),
		TimeStr:       now.Format("15:04"),
		ShowPhotoDate: showPhotoDate,
		PhotoDateStr:  photoDateStr,
		ShowWeather:   opts.ShowWeather,
		Weather:       opts.Weather,
		ShowCalendar:  opts.ShowCalendar,
		Events:        filterEventsForLayout(opts.Layout, opts.Events, maxEvents),
		NextEvent:     nextEvent,
		IsPortrait:    opts.Height > opts.Width,
		IsSmall:       (opts.Width * opts.Height) < 500000,
		PhotoRatio:    photoRatio,
	}

	var htmlBuf bytes.Buffer
	if err := s.tmpl.Execute(&htmlBuf, data); err != nil {
		return "", fmt.Errorf("failed to execute template: %w", err)
	}
	return htmlBuf.String(), nil
}

// screenshot renders HTML to an image using headless Chrome
func (s *RendererService) screenshot(html string, width, height int) (image.Image, error) {
	page, err := s.browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		return nil, fmt.Errorf("failed to create page: %w", err)
	}
	defer page.Close()

	// Set viewport to exact device dimensions
	if err := page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             width,
		Height:            height,
		DeviceScaleFactor: 1,
	}); err != nil {
		return nil, fmt.Errorf("failed to set viewport: %w", err)
	}

	if err := page.SetDocumentContent(html); err != nil {
		return nil, fmt.Errorf("failed to set page content: %w", err)
	}

	// Wait for fonts and images to load
	page.MustWaitStable()

	if _, err := page.Eval(dropOverflowingEventsJS); err != nil {
		return nil, fmt.Errorf("failed to fit events: %w", err)
	}

	// Take screenshot
	screenshot, err := page.Screenshot(true, &proto.PageCaptureScreenshot{
		Format: proto.PageCaptureScreenshotFormatPng,
		Clip: &proto.PageViewport{
			X:      0,
			Y:      0,
			Width:  float64(width),
			Height: float64(height),
			Scale:  1,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to take screenshot: %w", err)
	}

	// Decode PNG screenshot to image.Image
	img, err := png.Decode(bytes.NewReader(screenshot))
	if err != nil {
		return nil, fmt.Errorf("failed to decode screenshot: %w", err)
	}

	return img, nil
}

type templateData struct {
	Layout        string
	DisplayMode   string // "cover" or "fit"
	Width         int
	Height        int
	PhotoBase64   string
	FontBase64    string
	DPMM          float64 // dots per mm (kept for compatibility)
	BaseUnit      float64 // min(width,height)/100, for viewport-relative sizing
	ShowDate      bool
	DateStr       string // short: "Mon, Jan 02"
	DateStrLong   string // long: "Monday, January 02, 2006"
	TimeStr       string
	ShowPhotoDate bool
	PhotoDateStr  string // photo creation date, short format
	ShowWeather   bool
	Weather       *weather.CurrentWeather
	ShowCalendar  bool
	Events        []gcalendar.Event
	NextEvent     *gcalendar.Event
	IsPortrait    bool
	IsSmall       bool
	PhotoPosition string  // CSS object-position
	Bars          string  // CSS color
	PhotoRatio    float64 // fraction of screen for photo (0.0-1.0)
}

func imageToBase64(img image.Image) (string, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func calcDPMM(logicalW, logicalH, nativeW, nativeH int) float64 {
	key := fmt.Sprintf("%dx%d", nativeW, nativeH)
	profile, ok := displayProfiles[key]
	if !ok {
		// Also try with swapped dimensions (portrait vs landscape of same panel)
		key = fmt.Sprintf("%dx%d", nativeH, nativeW)
		profile, ok = displayProfiles[key]
		if !ok {
			// Default: assume ~150 DPI
			return 150.0 / 25.4
		}
	}
	// Use the horizontal DPI
	dpi := float64(nativeW) / (profile.WidthMM / 25.4)
	return dpi / 25.4
}

// resolveMaxEvents returns the frame's own event count when set, else the
// layout's default for the panel size.
func resolveMaxEvents(override int, layout string, w, h int) int {
	if override > 0 {
		return min(override, model.MaxCalendarEventsLimit)
	}
	return calcMaxEvents(layout, w, h)
}

func calcMaxEvents(layout string, w, h int) int {
	pixels := w * h
	isSmall := pixels < 500000

	switch layout {
	case model.LayoutPhotoInfo:
		if isSmall {
			return 2
		}
		return 8
	case model.LayoutPhotoOverlay:
		if isSmall {
			return 1
		}
		return 3
	case model.LayoutSidePanel:
		if isSmall {
			return 2
		}
		return 6
	default:
		return 1
	}
}

func calcPhotoRatio(layout string, w, h int) float64 {
	isPortrait := h > w
	isSmall := (w * h) < 500000

	switch layout {
	case model.LayoutPhotoInfo:
		if isPortrait {
			if isSmall {
				return 0.65
			}
			return 0.60
		}
		return 0.75
	case model.LayoutSidePanel:
		if isPortrait {
			// Falls back to top/bottom layout in portrait
			return 0.60
		}
		return 0.80
	default:
		return 1.0 // photo_overlay: full screen
	}
}

// photoPosition is where a layout crops the photo, for CSS: with its
// faces in view, else around the center.
func photoPosition(opts RenderOptions) string {
	x, y := 0.5, 0.5
	if opts.DisplayMode != "fit" && opts.Photo != nil && !opts.Photo.Bounds().Empty() {
		// The info strip is as large as its text, up to a limit. What is seen
		// next to the largest one is seen next to any other.
		w, h := opts.Width, opts.Height
		smallW, smallH := w, h
		switch {
		case opts.Layout != model.LayoutPhotoInfo && opts.Layout != model.LayoutSidePanel:
		case h > w:
			smallH = h * 80 / 100
		default:
			smallW = int(float64(w) * calcPhotoRatio(opts.Layout, w, h))
		}
		if opts.Layout == model.LayoutSidePanel { // Its panel has one size
			w, h = smallW, smallH
		}
		found, size := faces.Detect(opts.Photo), opts.Photo.Bounds()
		x, _ = faces.CropFor(found, size.Dx(), size.Dy(), smallW, h)
		_, y = faces.CropFor(found, size.Dx(), size.Dy(), w, smallH)
	}
	return fmt.Sprintf("%.2f%% %.2f%%", x*100, y*100)
}

// dateFormat returns the Go time format string to use for date rendering.
// An empty string falls back to the default English short format.
func dateFormat(fmt string) string {
	if fmt == "" {
		return "Mon, Jan 02"
	}
	return fmt
}

// photoDateFormat returns the Go time format string for the photo's taken
// date: the frame's date format, except that the default (today's date as
// "Mon, Jan 02") has no year, which a photo's date needs.
// formatPhotoDate formats a photo date in the frame's timezone, or as is
// when it is a local wall-clock time (stored in UTC fields).
func formatPhotoDate(pd time.Time, local bool, timezone, format string) string {
	if local {
		pd = pd.UTC()
	} else if timezone != "" {
		if loc, err := time.LoadLocation(timezone); err == nil {
			pd = pd.In(loc)
		}
	}
	return pd.Format(photoDateFormat(format))
}

func photoDateFormat(fmt string) string {
	if fmt == "" {
		return "Jan 02, 2006"
	}
	return fmt
}

func limitEvents(events []gcalendar.Event, max int) []gcalendar.Event {
	if len(events) <= max {
		return events
	}
	return events[:max]
}

// filterEventsForLayout selects and limits events based on layout type.
// For layouts with very limited space (maxEvents=1), skip all-day events
// in favor of timed events that are more useful to display.
func filterEventsForLayout(layout string, events []gcalendar.Event, maxEvents int) []gcalendar.Event {
	if maxEvents <= 1 {
		return filterOverlayEvents(events, maxEvents)
	}
	return limitEvents(events, maxEvents)
}

// filterOverlayEvents filters events for the overlay layout on small screens.
// When maxEvents is 1, skip all-day events in favor of timed events that are
// more useful to display in limited space.
func filterOverlayEvents(events []gcalendar.Event, maxEvents int) []gcalendar.Event {
	if maxEvents > 1 || len(events) == 0 {
		return limitEvents(events, maxEvents)
	}
	// maxEvents == 1: prefer the first timed event over all-day events
	for i := range events {
		if !events[i].AllDay {
			return []gcalendar.Event{events[i]}
		}
	}
	// If we get here, all events are all-day events.
	// Fallback to showing the first all-day event instead of nothing.
	return []gcalendar.Event{events[0]}
}

// dropOverflowingEventsJS hides the last events until the rest fit whole in
// their panel and on screen, so a full panel ends on a whole row.
const dropOverflowingEventsJS = `() => {
  document.querySelectorAll('.info-panel, .overlay').forEach((box) => {
    const items = [...box.querySelectorAll('.event-item, .event-inline')];
    const overflows = () => {
      const b = box.getBoundingClientRect();
      const top = Math.max(b.top, 0);
      let bottom = Math.min(b.bottom, window.innerHeight);
      const first = box.firstElementChild;
      if (first && first.getBoundingClientRect().top < top - 0.5) return true;
      const last = items.filter((el) => el.style.display !== 'none').pop();
      if (!last) return false;
      if (last.parentElement.classList.contains('events-list')) {
        bottom = Math.min(bottom, last.parentElement.getBoundingClientRect().bottom);
      }
      return last.getBoundingClientRect().bottom > bottom + 0.5;
    };
    for (let i = items.length - 1; i > 0 && overflows(); i--) {
      items[i].style.display = 'none';
    }
  });
}`

func init() {
	// Suppress rod's own logging
	log.SetFlags(log.LstdFlags)
}

// The HTML/CSS template for all 3 layouts
const layoutTemplate = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<style>
  {{if .FontBase64}}
  @font-face {
    font-family: 'Material Symbols Outlined';
    src: url(data:font/ttf;base64,{{.FontBase64}}) format('truetype');
  }
  {{end}}
  * { margin: 0; padding: 0; box-sizing: border-box; }
  body {
    width: {{.Width}}px;
    height: {{.Height}}px;
    overflow: hidden;
    font-family: 'Noto Sans', 'Arial', sans-serif;
    background: #000;
    color: #fff;
  }

  /* Viewport-relative sizing: BaseUnit = 1% of smaller screen dimension */
  :root {
    /* Sizes as percentage of min(width, height) */
    --body-size: {{printf "%.1f" (mul .BaseUnit 4.7)}}px;
    --secondary-size: {{printf "%.1f" (mul .BaseUnit 4.0)}}px;
    --heading-size: {{printf "%.1f" (mul .BaseUnit 6.8)}}px;
    --time-size: {{printf "%.1f" (mul .BaseUnit 10.4)}}px;
    --icon-size: {{printf "%.1f" (mul .BaseUnit 13.5)}}px;
    --small-icon-size: {{printf "%.1f" (mul .BaseUnit 8.3)}}px;
    --padding: {{printf "%.1f" (mul .BaseUnit 3.6)}}px;
    --gap: {{printf "%.1f" (mul .BaseUnit 2.6)}}px;
  }

  .material-symbols-outlined {
    font-family: 'Material Symbols Outlined';
    font-weight: normal;
    font-style: normal;
    display: inline-block;
    line-height: 1;
    text-transform: none;
    letter-spacing: normal;
    word-wrap: normal;
    white-space: nowrap;
    direction: ltr;
    font-variation-settings: 'FILL' 1;
  }

  .photo-date {
    font-size: var(--secondary-size);
    opacity: 0.75;
    display: flex;
    align-items: center;
    gap: 0.3em;
  }
  .photo-date .material-symbols-outlined {
    font-size: 1.1em;
  }

  .photo-area {
    position: relative;
    overflow: hidden;
    {{if .Bars}}background: {{.Bars}};{{end}}
    z-index: 0; /* Create stacking context so child z-indices don't bleed into parent */
  }

  img.photo {
    width: 100%;
    height: 100%;
    object-fit: {{if eq .DisplayMode "fit"}}contain{{else}}cover{{end}};
    object-position: {{.PhotoPosition}};
    display: block;
    position: relative;
    z-index: 1;
  }

  .photo-blur {
    position: absolute;
    inset: -20px;
    width: calc(100% + 40px);
    height: calc(100% + 40px);
    object-fit: cover;
    filter: blur(20px) brightness(0.9);
    z-index: 0;
  }

  .info-panel {
    background: #ffffff;
    color: #000;
    padding: var(--padding);
    display: flex;
    flex-direction: column;
    justify-content: center;
    overflow: hidden;
  }

  .info-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: var(--gap);
  }

  .date {
    font-size: var(--heading-size);
    font-weight: 600;
  }

  .time-display {
    font-size: var(--time-size);
    font-weight: 300;
    letter-spacing: 2px;
  }

  .weather-block {
    display: flex;
    align-items: center;
    gap: var(--gap);
  }

  .weather-icon {
    font-size: var(--icon-size);
  }

  .weather-icon-small {
    font-size: var(--small-icon-size);
  }

  .weather-details {
    font-size: var(--secondary-size);
  }

  .weather-temp {
    font-size: var(--heading-size);
    font-weight: 600;
  }

  .divider {
    border: none;
    border-top: 1px solid #000;
    margin: var(--gap) 0;
  }

  .events-list {
    list-style: none;
    overflow: hidden;
  }

  .event-item {
    display: flex;
    align-items: baseline;
    gap: var(--gap);
    padding: calc(var(--gap) * 0.4) 0;
    font-size: var(--body-size);
  }

  .event-time {
    font-weight: 600;
    white-space: nowrap;
    min-width: 4em;
    font-size: var(--secondary-size);
  }

  .event-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* Scale down info panel text */
  {{if .IsSmall}}
  .info-panel {
    --body-size: {{printf "%.1f" (mul .BaseUnit 3.5)}}px;
    --secondary-size: {{printf "%.1f" (mul .BaseUnit 3.0)}}px;
    --heading-size: {{printf "%.1f" (mul .BaseUnit 4.5)}}px;
    --icon-size: {{printf "%.1f" (mul .BaseUnit 9.0)}}px;
    --small-icon-size: {{printf "%.1f" (mul .BaseUnit 6.0)}}px;
    --padding: {{printf "%.1f" (mul .BaseUnit 2.4)}}px;
    --gap: {{printf "%.1f" (mul .BaseUnit 1.6)}}px;
  }
  {{else}}
  .info-panel {
    --body-size: {{printf "%.1f" (mul .BaseUnit 3.1)}}px;
    --secondary-size: {{printf "%.1f" (mul .BaseUnit 2.6)}}px;
    --heading-size: {{printf "%.1f" (mul .BaseUnit 4.4)}}px;
    --icon-size: {{printf "%.1f" (mul .BaseUnit 8.8)}}px;
    --small-icon-size: {{printf "%.1f" (mul .BaseUnit 5.5)}}px;
    --padding: {{printf "%.1f" (mul .BaseUnit 3.1)}}px;
    --gap: {{printf "%.1f" (mul .BaseUnit 2.1)}}px;
  }
  {{end}}

  /* --- LAYOUT 1: Photo + Info Strip --- */
  .layout-photo_info {
    display: flex;
    width: 100%;
    height: 100%;
  }
  .layout-photo_info.portrait {
    flex-direction: column;
  }
  .layout-photo_info.landscape {
    flex-direction: row;
  }
  .layout-photo_info .photo-area {
    flex: 1 1 0;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
    position: relative;
  }
  .layout-photo_info.portrait .info-panel {
    flex: 0 0 auto;
    max-height: 20%;
    min-height: 0;
    overflow: hidden;
  }
  .layout-photo_info.landscape .info-panel {
    flex: 0 0 auto;
    max-width: 25%;
    min-width: 0;
    overflow: hidden;
  }

  /* --- LAYOUT 2: Full Photo + Bottom Overlay --- */
  .layout-photo_overlay {
    position: relative;
    width: 100%;
    height: 100%;
  }
  .layout-photo_overlay .photo-area {
    width: 100%;
    height: 100%;
  }
  .layout-photo_overlay .overlay {
    position: absolute;
    bottom: 0;
    left: 0;
    right: 0;
    padding: var(--padding);
    padding-top: calc(var(--padding) * 4);
    color: #fff;
    display: flex;
    justify-content: space-between;
    align-items: flex-end;
    gap: var(--padding);
    background: linear-gradient(to bottom, rgba(0,0,0,0) 0%, rgba(0,0,0,0.35) 30%, rgba(0,0,0,0.43) 60%, rgba(0,0,0,0.55) 100%);
  }
  .layout-photo_overlay .overlay-left {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: calc(var(--gap) * 0.5);
  }
  .layout-photo_overlay .overlay-right {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: calc(var(--gap) * 0.5);
  }
  .layout-photo_overlay .overlay .date {
    font-size: var(--heading-size);
  }
  .layout-photo_overlay .overlay .event-inline {
    font-size: var(--secondary-size);
    opacity: 0.9;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  /* --- LAYOUT 3: Side Panel --- */
  .layout-side_panel {
    display: flex;
    width: 100%;
    height: 100%;
  }
  .layout-side_panel.portrait {
    flex-direction: column;
  }
  .layout-side_panel.landscape {
    flex-direction: row;
  }
  .layout-side_panel.landscape .photo-area {
    flex: 0 0 {{printf "%.0f" (mul .PhotoRatio 100)}}%;
    overflow: hidden;
  }
  .layout-side_panel.landscape .info-panel {
    flex: 1;
    min-width: 0;
    justify-content: center;
    padding: calc(var(--padding) * 1.2);
  }
  .layout-side_panel.landscape .info-header {
    flex-direction: column;
    align-items: flex-start;
    justify-content: flex-start;
    gap: calc(var(--gap) * 0.5);
    margin-bottom: 0;
  }
  .layout-side_panel.landscape .weather-icon {
    font-size: var(--small-icon-size);
  }
  .layout-side_panel.landscape .weather-block {
    gap: calc(var(--gap) * 0.6);
  }
  .layout-side_panel.landscape .divider {
    margin-top: calc(var(--gap) * 1.2);
  }
  .layout-side_panel.portrait .divider,
  .layout-side_panel.portrait .events-list {
    margin-top: auto;
  }
  .layout-side_panel.portrait .photo-area {
    flex: 0 0 80%;
    overflow: hidden;
  }
  .layout-side_panel.portrait .info-panel {
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }

</style>
</head>
<body>

{{if eq .Layout "photo_info"}}
<!-- LAYOUT 1: Photo + Info Strip -->
<div class="layout-photo_info {{if .IsPortrait}}portrait{{else}}landscape{{end}}">
  <div class="photo-area">
    {{if and (eq .DisplayMode "fit") (not .Bars)}}<img class="photo-blur" src="data:image/jpeg;base64,{{.PhotoBase64}}">{{end}}
    <img class="photo" src="data:image/jpeg;base64,{{.PhotoBase64}}">
  </div>
  <div class="info-panel">
    <div class="info-header">
      {{if or .ShowDate .ShowPhotoDate}}
      <div>
        {{if .ShowDate}}<div class="date">{{.DateStr}}</div>{{end}}
        {{if .ShowPhotoDate}}<div class="photo-date"><span class="material-symbols-outlined">photo_camera</span> {{.PhotoDateStr}}</div>{{end}}
      </div>
      {{end}}
      {{if and .ShowWeather .Weather}}
      <div class="weather-block">
        <span class="material-symbols-outlined weather-icon">{{.Weather.IconName}}</span>
        <div>
          <div class="weather-temp">{{printf "%.1f" .Weather.Temperature}}&deg;C</div>
          <div class="weather-details">{{.Weather.Humidity}}% humidity</div>
        </div>
      </div>
      {{end}}
    </div>

    {{if and .ShowCalendar (gt (len .Events) 0)}}
    <hr class="divider">
    <ul class="events-list">
      {{range .Events}}
      <li class="event-item">
        <span class="event-time">{{formatEventTime .}}</span>
        <span class="event-title">{{.Summary}}</span>
      </li>
      {{end}}
    </ul>
    {{end}}
  </div>
</div>

{{else if eq .Layout "photo_overlay"}}
<!-- LAYOUT 2: Full Photo + Bottom Overlay -->
<div class="layout-photo_overlay">
  <div class="photo-area">
    {{if and (eq .DisplayMode "fit") (not .Bars)}}<img class="photo-blur" src="data:image/jpeg;base64,{{.PhotoBase64}}">{{end}}
    <img class="photo" src="data:image/jpeg;base64,{{.PhotoBase64}}">
  </div>
  {{if or .ShowDate .ShowPhotoDate .ShowWeather .ShowCalendar}}
  <div class="overlay">
    <div class="overlay-left">
      {{if .ShowDate}}
      <div class="date">{{.DateStr}}</div>
      {{end}}
      {{if .ShowPhotoDate}}<div class="photo-date"><span class="material-symbols-outlined">photo_camera</span> {{.PhotoDateStr}}</div>{{end}}
      {{if and .ShowCalendar .NextEvent}}
      <div class="event-inline">
        {{formatEventTime .NextEvent}} &mdash; {{.NextEvent.Summary}}
      </div>
      {{end}}
      {{if and .ShowCalendar (gt (len .Events) 1)}}
        {{range $i, $ev := .Events}}
          {{if gt $i 0}}
          <div class="event-inline">
            {{formatEventTime $ev}} &mdash; {{$ev.Summary}}
          </div>
          {{end}}
        {{end}}
      {{end}}
    </div>
    {{if and .ShowWeather .Weather}}
    <div class="overlay-right">
      <span class="material-symbols-outlined weather-icon-small">{{.Weather.IconName}}</span>
      <div class="weather-details">{{printf "%.1f" .Weather.Temperature}}&deg;C &nbsp; {{.Weather.Humidity}}%</div>
    </div>
    {{end}}
  </div>
  {{end}}
</div>

{{else if eq .Layout "side_panel"}}
<!-- LAYOUT 3: Side Panel -->
<div class="layout-side_panel {{if .IsPortrait}}portrait{{else}}landscape{{end}}">
  <div class="photo-area">
    {{if and (eq .DisplayMode "fit") (not .Bars)}}<img class="photo-blur" src="data:image/jpeg;base64,{{.PhotoBase64}}">{{end}}
    <img class="photo" src="data:image/jpeg;base64,{{.PhotoBase64}}">
  </div>
  <div class="info-panel">
    {{if or .ShowDate .ShowPhotoDate (and .ShowWeather .Weather)}}
    <div class="info-header">
      {{if .ShowDate}}<div class="date">{{.DateStr}}</div>{{end}}
      {{if .ShowPhotoDate}}<div class="photo-date"><span class="material-symbols-outlined">photo_camera</span> {{.PhotoDateStr}}</div>{{end}}
      {{if and .ShowWeather .Weather}}
      <div class="weather-block">
        <span class="material-symbols-outlined weather-icon">{{.Weather.IconName}}</span>
        <div>
          <div class="weather-temp">{{printf "%.1f" .Weather.Temperature}}&deg;C</div>
          <div class="weather-details">{{.Weather.Description}} &middot; {{.Weather.Humidity}}%</div>
        </div>
      </div>
      {{end}}
    </div>
    {{end}}

    {{if and .ShowCalendar (gt (len .Events) 0)}}
    <hr class="divider">
    <ul class="events-list">
      {{range .Events}}
      <li class="event-item">
        <span class="event-time">{{formatEventTime .}}</span>
        <span class="event-title">{{.Summary}}</span>
      </li>
      {{end}}
    </ul>
    {{end}}
  </div>
</div>

{{else}}
<!-- Default: same as photo_overlay -->
<div class="layout-photo_overlay">
  <div class="photo-area">
    {{if and (eq .DisplayMode "fit") (not .Bars)}}<img class="photo-blur" src="data:image/jpeg;base64,{{.PhotoBase64}}">{{end}}
    <img class="photo" src="data:image/jpeg;base64,{{.PhotoBase64}}">
  </div>
  {{if or .ShowDate .ShowPhotoDate .ShowWeather .ShowCalendar}}
  <div class="overlay">
    <div class="overlay-left">
      {{if .ShowDate}}
      <div class="date">{{.DateStr}}</div>
      {{end}}
      {{if .ShowPhotoDate}}<div class="photo-date"><span class="material-symbols-outlined">photo_camera</span> {{.PhotoDateStr}}</div>{{end}}
      {{if and .ShowCalendar .NextEvent}}
      <div class="event-inline">
        {{formatEventTime .NextEvent}} &mdash; {{.NextEvent.Summary}}
      </div>
      {{end}}
    </div>
    {{if and .ShowWeather .Weather}}
    <div class="overlay-right">
      <span class="material-symbols-outlined weather-icon-small">{{.Weather.IconName}}</span>
      <div class="weather-details">{{printf "%.1f" .Weather.Temperature}}&deg;C &nbsp; {{.Weather.Humidity}}%</div>
    </div>
    {{end}}
  </div>
  {{end}}
</div>
{{end}}

</body>
</html>`

// mul is a template helper for multiplication
func mul(a, b float64) float64 {
	return math.Round(a * b)
}
