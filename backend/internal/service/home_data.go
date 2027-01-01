package service

// What widgets show from Home Assistant: the few values they need, never an
// entity's attributes as they are, which can hold access tokens.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	xdraw "golang.org/x/image/draw"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/homeassistant"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

var errNoHomeAssistant = errors.New("Home Assistant is not connected")

const (
	// How long what was last read is shown while Home Assistant doesn't answer
	keepHomeData = 24 * time.Hour
	maxKept      = 500
	// As many as the largest panel has room for
	maxListed = 60
	maxPoints = 240
	noValue   = "–"
)

// homeData reads from Home Assistant and remembers what it read last.
type homeData struct {
	client func() *homeassistant.Client

	mu   sync.Mutex
	last map[string]keptData
	zone string
	from string // The address of the Home Assistant the zone is from
}

type keptData struct {
	at time.Time
	as homeValue
}

func (h *homeData) sources() map[string]widget.Source {
	return map[string]widget.Source{
		widget.FromState:   h.kept(widget.FromState, h.state),
		widget.FromStates:  h.kept(widget.FromStates, h.states),
		widget.FromHistory: h.kept(widget.FromHistory, h.history),
		widget.FromEvents:  h.kept(widget.FromEvents, h.events),
		widget.FromTodo:    h.kept(widget.FromTodo, h.todo),
		// Not the last one: it would pass for what is there now
		widget.FromCamera: h.camera,
	}
}

func (h *homeData) connected() (*homeassistant.Client, error) {
	if h.client != nil {
		if client := h.client(); client != nil {
			return client, nil
		}
	}
	return nil, errNoHomeAssistant
}

// homeValue is what was read, in the words of the day it is shown: what was
// "Tomorrow" when it was read can be "Today" by then.
type homeValue func(now time.Time) map[string]any

type homeSource func(ctx context.Context, client *homeassistant.Client, args map[string]any, now time.Time) (homeValue, error)

// kept is a source that falls back to what it gave last. "stale" says when
// that was, and is "" for what is up to date.
func (h *homeData) kept(from string, read homeSource) widget.Source {
	return func(ctx context.Context, args map[string]any, now time.Time) (any, error) {
		client, err := h.connected()
		if err != nil {
			return nil, err
		}
		asked, err := json.Marshal([]any{client.URL, from, args, now.Location().String()})
		if err != nil {
			return nil, err
		}
		key := string(asked)
		as, err := read(ctx, client, args, now)
		h.mu.Lock()
		defer h.mu.Unlock()
		if err == nil {
			h.keep(key, keptData{at: now, as: as})
			value := as(now)
			value["stale"] = ""
			return value, nil
		}
		last, ok := h.last[key]
		if !ok || now.Sub(last.at) > keepHomeData || errors.Is(err, homeassistant.ErrNotFound) {
			return nil, err
		}
		old := last.as(now)
		old["stale"] = timeText(last.at.In(now.Location()), now)
		return old, nil
	}
}

func (h *homeData) keep(key string, one keptData) {
	if h.last == nil {
		h.last = map[string]keptData{}
	}
	if len(h.last) >= maxKept {
		// Those of widgets changed since, first of all
		oldest := ""
		for k, v := range h.last {
			if oldest == "" || v.at.Before(h.last[oldest].at) {
				oldest = k
			}
		}
		delete(h.last, oldest)
	}
	h.last[key] = one
}

// timeZone is Home Assistant's, nil if it isn't known.
func (h *homeData) timeZone(ctx context.Context) *time.Location {
	client, err := h.connected()
	if err != nil {
		return nil
	}
	h.mu.Lock()
	name := h.zone
	if h.from != client.URL {
		name = ""
	}
	h.mu.Unlock()
	if name == "" {
		if name, err = client.TimeZone(ctx); err != nil || name == "" {
			return nil
		}
		h.mu.Lock()
		h.zone, h.from = name, client.URL
		h.mu.Unlock()
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return zone
}

func entityArg(args map[string]any) string {
	id, _ := args["entity"].(string)
	return id
}

func numberArg(args map[string]any, name string, low, high, fallback float64) float64 {
	n := fallback
	switch v := args[name].(type) {
	case float64:
		n = v
	case int:
		n = float64(v)
	}
	return min(max(n, low), high)
}

func (h *homeData) state(ctx context.Context, client *homeassistant.Client, args map[string]any, now time.Time) (homeValue, error) {
	state, err := client.State(ctx, entityArg(args))
	if err != nil {
		return nil, err
	}
	return func(now time.Time) map[string]any { return stateData(&state, now) }, nil
}

func (h *homeData) states(ctx context.Context, client *homeassistant.Client, args map[string]any, now time.Time) (homeValue, error) {
	ids, _ := args["entities"].([]any)
	states := make([]homeassistant.State, len(ids))
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i, one := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, _ := one.(string)
			state, err := client.State(ctx, id)
			if err != nil {
				state = homeassistant.State{EntityID: id, State: "unavailable"}
			}
			states[i], errs[i] = state, err
		}()
	}
	wg.Wait()
	// One that was removed leaves the others; no answer is no answer
	for _, err := range errs {
		if err != nil && !errors.Is(err, homeassistant.ErrNotFound) {
			return nil, err
		}
	}
	return func(now time.Time) map[string]any {
		items := make([]map[string]any, len(states))
		for i := range states {
			items[i] = stateData(&states[i], now)
		}
		return map[string]any{"items": items}
	}, nil
}

func stateData(s *homeassistant.State, now time.Time) map[string]any {
	text, unit := stateText(s, now)
	var number any
	if n, ok := finite(s.State); ok {
		number = n
	}
	return map[string]any{
		"name": s.Name(), "state": s.State, "text": text, "unit": unit, "number": number,
		"icon": stateIcon(s), "changed": s.LastChanged.In(now.Location()).Format(time.RFC3339),
	}
}

func finite(text string) (float64, bool) {
	n, err := strconv.ParseFloat(text, 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

// onOff are the words for on and off by a binary sensor's kind.
var onOff = map[string][2]string{
	"battery": {"Low", "Normal"}, "battery_charging": {"Charging", "Not charging"},
	"carbon_monoxide": {"Detected", "Clear"}, "cold": {"Cold", "Normal"},
	"connectivity": {"Connected", "Disconnected"}, "door": {"Open", "Closed"},
	"garage_door": {"Open", "Closed"}, "gas": {"Detected", "Clear"}, "heat": {"Hot", "Normal"},
	"light": {"Light", "Dark"}, "lock": {"Unlocked", "Locked"}, "moisture": {"Wet", "Dry"},
	"motion": {"Motion", "Clear"}, "moving": {"Moving", "Still"}, "occupancy": {"Occupied", "Clear"},
	"opening": {"Open", "Closed"}, "plug": {"Plugged in", "Unplugged"}, "power": {"On", "Off"},
	"presence": {"Home", "Away"}, "problem": {"Problem", "OK"}, "running": {"Running", "Not running"},
	"safety": {"Unsafe", "Safe"}, "smoke": {"Detected", "Clear"}, "sound": {"Detected", "Clear"},
	"tamper": {"Tampered", "OK"}, "update": {"Update available", "Up to date"},
	"vibration": {"Detected", "Clear"}, "window": {"Open", "Closed"},
}

// words for states that don't read as one.
var stateWords = map[string]string{
	"not_home": "Away", "partlycloudy": "Partly cloudy", "clear-night": "Clear night",
	"lightning-rainy": "Thunderstorm", "snowy-rainy": "Sleet", "windy-variant": "Windy",
}

// stateText is a state as people read it, and its unit.
func stateText(s *homeassistant.State, now time.Time) (text, unit string) {
	domain, kind := homeassistant.Domain(s.EntityID), s.Text("device_class")
	switch {
	case s.State == "" || s.State == "unknown" || s.State == "unavailable":
		return noValue, ""
	case domain == "binary_sensor" && (s.State == "on" || s.State == "off"):
		words, ok := onOff[kind]
		if !ok {
			words = [2]string{"On", "Off"}
		}
		if s.State == "on" {
			return words[0], ""
		}
		return words[1], ""
	}
	if at, err := time.Parse(time.RFC3339, s.State); err == nil {
		return timeText(at.In(now.Location()), now), ""
	}
	if day, err := time.Parse(time.DateOnly, s.State); err == nil {
		return dayText(day, now), ""
	}
	if n, ok := finite(s.State); ok {
		return numberText(s.State, n), s.Text("unit_of_measurement")
	}
	if word, ok := stateWords[s.State]; ok {
		return word, ""
	}
	// Text of its own, such as a sensor's, is left as it is
	if domain == "sensor" && kind != "enum" || domain == "input_text" || domain == "text" ||
		domain == "input_select" || domain == "select" {
		return s.State, ""
	}
	text = strings.ReplaceAll(s.State, "_", " ")
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:], ""
}

// numberText leaves out digits that say nothing at a glance.
func numberText(as string, n float64) string {
	if strings.ContainsAny(as, "eE") {
		return strconv.FormatFloat(n, 'g', 4, 64)
	}
	_, decimals, _ := strings.Cut(as, ".")
	most := 2
	if abs := math.Abs(n); abs >= 1000 {
		most = 0
	} else if abs >= 10 {
		most = 1
	}
	text := strconv.FormatFloat(n, 'f', min(len(decimals), most), 64)
	if strings.Trim(text, "-0.") == "" {
		text = strings.TrimPrefix(text, "-")
	}
	return text
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// timeText is a time, with its day if that isn't today.
func timeText(at, now time.Time) string {
	if sameDay(at, now) {
		return at.Format("15:04")
	}
	return dayText(at, now) + ", " + at.Format("15:04")
}

func dayText(day, now time.Time) string {
	switch {
	case sameDay(day, now):
		return "Today"
	case sameDay(day, now.AddDate(0, 0, 1)):
		return "Tomorrow"
	case day.Year() != now.Year() && math.Abs(day.Sub(now).Hours()) > 180*24:
		return day.Format("Jan 2, 2006")
	}
	return day.Format("Mon, Jan 2")
}

var kindIcons = map[string]string{
	"temperature": "device_thermostat", "humidity": "humidity_mid", "moisture": "water_drop",
	"battery": "battery_full", "battery_charging": "battery_charging_full",
	"power": "bolt", "energy": "bolt", "current": "bolt", "voltage": "bolt",
	"gas": "local_fire_department", "water": "water_drop",
	"door": "door_front", "garage_door": "garage", "window": "window", "opening": "door_front",
	"lock": "lock", "motion": "directions_walk", "occupancy": "person", "presence": "person",
	"smoke": "detector_smoke", "carbon_monoxide": "detector_co", "carbon_dioxide": "co2",
	"pressure": "speed", "atmospheric_pressure": "speed", "wind_speed": "air", "speed": "speed",
	"precipitation": "rainy", "illuminance": "light_mode", "light": "light_mode",
	"signal_strength": "signal_cellular_alt", "connectivity": "wifi", "plug": "power",
	"monetary": "payments", "timestamp": "schedule", "date": "calendar_today", "duration": "timer",
	"weight": "scale", "distance": "straighten", "problem": "warning", "safety": "warning",
	"pm25": "airwave", "pm10": "airwave", "aqi": "airwave",
	"volatile_organic_compounds": "airwave", "update": "system_update_alt",
}

var domainIcons = map[string]string{
	"light": "lightbulb", "switch": "toggle_on", "input_boolean": "toggle_on", "lock": "lock",
	"cover": "blinds", "climate": "thermostat", "fan": "mode_fan", "person": "person",
	"device_tracker": "location_on", "weather": "partly_cloudy_day", "sun": "sunny",
	"media_player": "speaker", "vacuum": "vacuum", "alarm_control_panel": "shield",
	"timer": "timer", "counter": "tag", "calendar": "calendar_today", "todo": "checklist",
	"camera": "videocam", "update": "system_update_alt", "zone": "location_on",
}

// stateIcon is the icon for the kind of an entity, "" for none.
func stateIcon(s *homeassistant.State) string {
	if icon := kindIcons[s.Text("device_class")]; icon != "" {
		return icon
	}
	return domainIcons[homeassistant.Domain(s.EntityID)]
}

// history is a number over the last hours: points of [time in ms, value], null
// where there was none.
func (h *homeData) history(ctx context.Context, client *homeassistant.Client, args map[string]any, now time.Time) (homeValue, error) {
	id := entityArg(args)
	state, err := client.State(ctx, id)
	if err != nil {
		return nil, err
	}
	from := now.Add(-time.Duration(numberArg(args, "hours", 1, 168, 24) * float64(time.Hour)))
	past, err := client.History(ctx, id, from, now)
	if err != nil {
		return nil, err
	}
	points, to := historyPoints(past, from, now), now
	return func(now time.Time) map[string]any {
		text, unit := stateText(&state, now)
		return map[string]any{
			"name": state.Name(), "text": text, "unit": unit, "from": from.UnixMilli(), "to": to.UnixMilli(),
			"points": points,
		}
	}, nil
}

// historyPoints are at most maxPoints: the average over each part of the time,
// as an entity can change many times a minute.
func historyPoints(past []homeassistant.Point, from, to time.Time) [][2]any {
	points := [][2]any{}
	step := to.Sub(from) / maxPoints
	var sum float64
	var count int
	slot := -1
	flush := func() {
		if count > 0 {
			middle := from.Add(step*time.Duration(slot) + step/2)
			points = append(points, [2]any{middle.UnixMilli(), sum / float64(count)})
		}
		sum, count = 0, 0
	}
	known := false
	var last float64
	for _, p := range past {
		at := p.At
		if at.Before(from) {
			at = from
		}
		if at.After(to) {
			break
		}
		if s := min(int(at.Sub(from)/step), maxPoints-1); s != slot {
			flush()
			slot = s
		}
		n, ok := finite(p.State)
		if !ok {
			if known {
				flush()
				points = append(points, [2]any{at.UnixMilli(), nil})
			}
			known = false
			continue
		}
		sum, count, known, last = sum+n, count+1, true, n
	}
	flush()
	if known {
		// It still is what it was at last
		points = append(points, [2]any{to.UnixMilli(), last})
	}
	return points
}

// events are what is coming up in a calendar, today first.
func (h *homeData) events(ctx context.Context, client *homeassistant.Client, args map[string]any, now time.Time) (homeValue, error) {
	id := entityArg(args)
	state, err := client.State(ctx, id)
	if err != nil {
		return nil, err
	}
	days := int(numberArg(args, "days", 1, 14, 7))
	end := time.Date(now.Year(), now.Month(), now.Day()+days, 0, 0, 0, 0, now.Location())
	events, err := client.Events(ctx, id, now, end)
	if err != nil {
		return nil, err
	}
	return func(now time.Time) map[string]any {
		return map[string]any{"name": state.Name(), "events": comingEvents(events, now, end)}
	}, nil
}

// comingEvents are those that aren't over and begin before end.
func comingEvents(events []homeassistant.Event, now, end time.Time) []map[string]any {
	type one struct {
		start time.Time
		data  map[string]any
	}
	var coming []one
	for _, e := range events {
		start, err := e.Start.In(now.Location())
		if err != nil {
			continue
		}
		finish, err := e.End.In(now.Location())
		if err != nil {
			finish = start
		}
		if finish.Before(now) || !start.Before(end) {
			continue
		}
		allDay := e.Start.DateTime == ""
		day, at := start, start.Format("15:04")
		if start.Before(now) && !sameDay(start, now) {
			day = now // Since an earlier day
			at = "Until " + finish.Format("15:04")
			if !sameDay(finish, now) {
				at = "All day"
			}
		}
		if allDay {
			at = "All day"
		}
		coming = append(coming, one{start, map[string]any{
			"day": dayText(day, now), "time": at, "title": e.Summary, "all_day": allDay,
			"start": start.Format(time.RFC3339), "end": finish.Format(time.RFC3339),
		}})
	}
	slices.SortStableFunc(coming, func(a, b one) int {
		// What began before today counts as today's
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		if a.start.Before(today) {
			a.start = today
		}
		if b.start.Before(today) {
			b.start = today
		}
		return a.start.Compare(b.start)
	})
	out := []map[string]any{}
	for _, e := range coming[:min(len(coming), maxListed)] {
		out = append(out, e.data)
	}
	return out
}

// todo is what is left on a list.
func (h *homeData) todo(ctx context.Context, client *homeassistant.Client, args map[string]any, now time.Time) (homeValue, error) {
	id := entityArg(args)
	state, err := client.State(ctx, id)
	if err != nil {
		return nil, err
	}
	items, err := client.Todos(ctx, id)
	if err != nil {
		return nil, err
	}
	return func(now time.Time) map[string]any {
		out := []map[string]any{}
		for _, item := range items[:min(len(items), maxListed)] {
			due := ""
			if at, err := time.Parse(time.RFC3339, item.Due); err == nil {
				due = timeText(at.In(now.Location()), now)
			} else if day, err := time.ParseInLocation(time.DateOnly, item.Due, now.Location()); err == nil {
				due = dayText(day, now)
			}
			out = append(out, map[string]any{"title": item.Summary, "due": due})
		}
		return map[string]any{"name": state.Name(), "items": out}
	}, nil
}

// camera is what a camera sees now, as a data URL: a widget can load nothing.
func (h *homeData) camera(ctx context.Context, args map[string]any, _ time.Time) (any, error) {
	client, err := h.connected()
	if err != nil {
		return nil, err
	}
	id := entityArg(args)
	file, err := client.Picture(ctx, id)
	if err != nil {
		return nil, err
	}
	img, _, err := imageops.Decode(bytes.NewReader(file))
	if err != nil {
		return nil, fmt.Errorf("the picture of %s: %w", id, err)
	}
	small := jpegWithin(img, frameLargeSide, xdraw.ApproxBiLinear)
	if small == nil {
		return nil, errors.New("could not scale the picture")
	}
	return map[string]any{"image": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(small)}, nil
}
