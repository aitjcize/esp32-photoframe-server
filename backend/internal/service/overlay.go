package service

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/gcalendar"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/weather"
)

// ClassicPage is the page made from a frame's own settings (show_date, layout,
// …), which frames had before there were widgets.
func ClassicPage(d *model.Device) widget.Page {
	page := widget.Page{Layout: d.Layout}
	switch d.Layout {
	case widget.LayoutStrip, widget.LayoutPanel:
	default:
		page.Layout = widget.LayoutOverlay
	}
	add := func(shown bool, zone, id string, settings map[string]any) {
		if shown {
			page.Items = append(page.Items, widget.Item{Zone: zone, Widget: widget.Find(id), Settings: settings})
		}
	}
	beside, below := widget.ZoneEnd, widget.ZoneBody
	if page.Layout == widget.LayoutPanel {
		beside = widget.ZoneStart
	}
	if page.Layout == widget.LayoutOverlay {
		below = widget.ZoneStart
	}
	date := map[string]any{"format": d.DateFormat}
	add(d.ShowDate, widget.ZoneStart, widget.Date, date)
	add(d.ShowPhotoDate, widget.ZoneStart, widget.PhotoDate, date)
	add(d.ShowWeather, beside, widget.Weather, map[string]any{
		"place": map[string]any{"lat": d.WeatherLat, "lon": d.WeatherLon},
	})
	add(d.ShowCalendar, below, widget.Calendar, map[string]any{
		"calendar": map[string]any{"id": d.CalendarID, "connection_id": d.CalendarConnectionID},
		"max":      min(d.MaxCalendarEvents, model.MaxCalendarEventsLimit),
	})
	return page
}

// PagePainter draws pages: a frame's own around its photo, and those of
// widgets.
type PagePainter struct {
	painter     *widget.Painter
	weather     *weather.Client
	connections *ConnectionManager
	home        *homeData
	// For the photos on pages (see UsePhotos)
	db      *gorm.DB
	sources *imagesource.Registry
	// What was asked for lately
	weathers      recent[*weather.CurrentWeather]
	previewPhotos recent[*imagesource.Response]
	previewEvents recent[any]
	previewHome   recent[any]
	drawn         pagePreviews
	trying        chan struct{} // Full while a widget is tried: see TryWidget
}

// NewPagePainter: homeAssistant gives the Home Assistant to read from, nil
// while there is none.
func NewPagePainter(painter *widget.Painter, forecast *weather.Client, connections *ConnectionManager, homeAssistant func() *homeassistant.Client) *PagePainter {
	return &PagePainter{
		painter: painter, weather: forecast, connections: connections, home: &homeData{client: homeAssistant},
		trying: make(chan struct{}, 1),
		// The forecast changes every 15 minutes
		weathers:      recent[*weather.CurrentWeather]{keep: 5 * time.Minute, most: 50},
		previewPhotos: recent[*imagesource.Response]{keep: 10 * time.Minute, most: 24},
		previewEvents: recent[any]{keep: 5 * time.Minute, most: 50},
		// Not longer: a preview kept as long is drawn again with what is there now
		previewHome: recent[any]{keep: previewFresh, most: 100},
	}
}

// UsePhotos gives it the sources for the photos on pages.
func (p *PagePainter) UsePhotos(db *gorm.DB, sources *imagesource.Registry) {
	p.db, p.sources = db, sources
}

// PagePicture is what a page is drawn for.
type PagePicture struct {
	Photo         image.Image
	Taken         PhotoTaken
	Item          string // The photo on a page that Photo is for, "" for the one it is around
	DisplayMode   string // "cover" or "fit"
	Width, Height int    // As the frame hangs
	Colors        ColorModel
	// Chosen has a preview show this photo as Item, in place of one it finds
	Chosen *ChosenPhoto
	// Examples has a preview show made-up data and photos only
	Examples bool
}

// ChosenPhoto is a photo to show in a preview.
type ChosenPhoto struct {
	Key  string // Tells it from others
	Load func() (image.Image, PhotoTaken, error)
}

// Paint draws a page, around a photo if it has one.
func (p *PagePainter) Paint(ctx context.Context, page widget.Page, pic PagePicture) (image.Image, error) {
	result, err := p.painter.Paint(ctx, p.scene(ctx, page, pic))
	return result.Image, err
}

// scene is a page with its data. The times are those of the place of its
// weather, else of Home Assistant if it shows something from there.
func (p *PagePainter) scene(ctx context.Context, page widget.Page, pic PagePicture) widget.Scene {
	now, taken := time.Now(), pic.Taken.asIs()
	weathers := &paintWeather{fetch: p.currentWeather}
	sources := p.home.sources()
	sources["calendar"], sources["weather"] = p.events, weathers.source
	if zone := p.zoneOf(ctx, page, weathers); zone != nil {
		now, taken = now.In(zone), pic.Taken
	} else {
		page.Items = slices.Clone(page.Items)
		for i := range page.Items {
			item := &page.Items[i]
			at := PhotoTaken{At: item.Taken, Local: item.TakenLocal}.asIs()
			item.Taken, item.TakenLocal = at.At, at.Local
		}
	}
	return widget.Scene{
		Page: page, Width: pic.Width, Height: pic.Height, Gray: pic.Colors.GrayLevels() > 0,
		Photo: pic.Photo, DisplayMode: pic.DisplayMode,
		Now: now, Taken: taken.At, TakenLocal: taken.Local, Sources: sources,
	}
}

func (p *PagePainter) zoneOf(ctx context.Context, page widget.Page, weathers *paintWeather) *time.Location {
	atHome := false
	for _, item := range page.Items {
		if item.Sample {
			continue
		}
		for _, spec := range item.Widget.Data {
			atHome = atHome || widget.FromHomeAssistant(spec.From)
		}
		for _, setting := range item.Widget.Settings {
			if setting.Type != widget.TypePlace {
				continue
			}
			if current, err := weathers.at(item.Settings[setting.Key]); err == nil && current.Timezone != "" {
				if zone, err := time.LoadLocation(current.Timezone); err == nil {
					return zone
				}
			}
		}
	}
	if !atHome {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return p.home.timeZone(ctx)
}

// paintWeather asks for the weather of a place once per picture.
type paintWeather struct {
	fetch func(lat, lon float64) (*weather.CurrentWeather, error)
	mu    sync.Mutex
	known map[[2]float64]func() (*weather.CurrentWeather, error)
}

func (w *paintWeather) at(place any) (*weather.CurrentWeather, error) {
	at, _ := place.(map[string]any)
	lat, _ := at["lat"].(float64)
	lon, _ := at["lon"].(float64)
	key := [2]float64{lat, lon}
	w.mu.Lock()
	get := w.known[key]
	if get == nil {
		get = sync.OnceValues(func() (*weather.CurrentWeather, error) { return w.fetch(lat, lon) })
		if w.known == nil {
			w.known = map[[2]float64]func() (*weather.CurrentWeather, error){}
		}
		w.known[key] = get
	}
	w.mu.Unlock()
	return get()
}

func (w *paintWeather) source(_ context.Context, args map[string]any, _ time.Time) (any, error) {
	current, err := w.at(args["place"])
	data := weatherData(current)
	if shown, ok := data.(map[string]any); ok {
		if at, _ := args["place"].(map[string]any); at["name"] != nil {
			shown["place"] = at["name"]
		}
	}
	return data, err
}

// asIs is the time as it is stored, for a frame whose time zone isn't known.
func (t PhotoTaken) asIs() PhotoTaken {
	if t.At == nil || t.Local {
		return t
	}
	_, offset := t.At.Zone()
	at := t.At.UTC().Add(time.Duration(offset) * time.Second)
	return PhotoTaken{At: &at, Local: true}
}

var errNoPlace = errors.New("no place set")

func (p *PagePainter) currentWeather(lat, lon float64) (*weather.CurrentWeather, error) {
	if lat == 0 || lon == 0 {
		return nil, errNoPlace
	}
	at := [2]string{fmt.Sprintf("%f", lat), fmt.Sprintf("%f", lon)}
	return p.weathers.get(at[0]+","+at[1], func() (*weather.CurrentWeather, error) {
		current, err := p.weather.GetWeather(at[0], at[1])
		if err != nil {
			log.Printf("Failed to fetch weather data: %v", err)
			return nil, err
		}
		return current, nil
	})
}

func weatherData(w *weather.CurrentWeather) any {
	if w == nil {
		return nil
	}
	return map[string]any{
		"temperature": w.Temperature, "humidity": w.Humidity,
		"icon": w.IconName(), "description": w.Description(),
	}
}

// events is the calendar source: what is left of today.
func (p *PagePainter) events(_ context.Context, args map[string]any, now time.Time) (any, error) {
	if p.connections == nil {
		return nil, ErrCalendarNotConnected
	}
	picked, _ := args["calendar"].(map[string]any)
	id, _ := picked["id"].(string)
	var account *uint
	if id := connectionOf(picked); id != 0 {
		account = &id
	}
	calendar, err := p.connections.CalendarForDevice(model.Device{CalendarConnectionID: account})
	if err != nil {
		return nil, err
	}
	zone := now.Location().String()
	if zone == "Local" {
		zone = ""
	}
	events, err := calendar.TodayEvents(id, zone)
	if err != nil {
		return nil, err
	}
	return eventData(events), nil
}

func eventData(events []gcalendar.Event) any {
	out := []map[string]any{}
	for _, e := range events {
		out = append(out, map[string]any{
			"time": gcalendar.FormatEventTime(e), "title": e.Summary, "all_day": e.AllDay,
			"start": e.Start.Format(time.RFC3339), "end": e.End.Format(time.RFC3339),
		})
	}
	return map[string]any{"events": out}
}

// Preview is a page as a browser can show it, with made-up weather and
// events. See widget.Painter.PreviewHTML for where the photo goes.
func (p *PagePainter) Preview(ctx context.Context, page widget.Page, pic PagePicture, bars string, w weather.CurrentWeather, events []gcalendar.Event) (string, error) {
	fixed := func(data any) widget.Source {
		return func(context.Context, map[string]any, time.Time) (any, error) { return data, nil }
	}
	return p.painter.PreviewHTML(ctx, widget.Scene{
		Page: page, Width: pic.Width, Height: pic.Height,
		Photo: pic.Photo, DisplayMode: pic.DisplayMode, Bars: bars,
		Now: time.Now(), Taken: pic.Taken.At, TakenLocal: pic.Taken.Local,
		Sources: map[string]widget.Source{"weather": fixed(weatherData(&w)), "calendar": fixed(eventData(events))},
	})
}
