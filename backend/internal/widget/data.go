package widget

import (
	"context"
	"fmt"
	"log"
	"maps"
	"sync"
	"time"
)

// Source fetches data for a widget. args are what the manifest asks for, with
// the settings filled in; now is in the frame's time zone.
type Source func(ctx context.Context, args map[string]any, now time.Time) (any, error)

const (
	defaultDateFormat = "Mon, Jan 02"
	// A photo's date needs a year
	defaultPhotoDateFormat = "Jan 02, 2006"
)

func textArg(args map[string]any, key, fallback string) string {
	if s, _ := args[key].(string); s != "" {
		return s
	}
	return fallback
}

// own are the sources that need nothing from outside.
func (s *Scene) own(from string, item Item) Source {
	switch from {
	case "time":
		return func(_ context.Context, args map[string]any, now time.Time) (any, error) {
			return map[string]string{
				"text": now.Format(textArg(args, "format", defaultDateFormat)),
				"iso":  now.Format(time.RFC3339),
			}, nil
		}
	case "photo":
		return func(_ context.Context, args map[string]any, now time.Time) (any, error) {
			at, local := s.Taken, s.TakenLocal
			if item.Widget.ID == Photo {
				at, local = item.Taken, item.TakenLocal // Not of the page's first
			}
			if at == nil {
				return map[string]string{"taken": ""}, nil
			}
			taken := at.In(now.Location())
			if local {
				taken = at.UTC()
			}
			return map[string]string{"taken": taken.Format(textArg(args, "format", defaultPhotoDateFormat))}, nil
		}
	}
	return nil
}

// failed is what a widget gets in place of data that could not be fetched.
// Why is in the log only: it can hold addresses.
var failed = map[string]string{"error": "not available"}

func isFailed(value any) bool {
	said, ok := value.(map[string]string)
	return ok && maps.Equal(said, failed)
}

// data fetches what an item's widget needs. What isn't there when ctx ends has
// an error in its place.
func (s *Scene) data(ctx context.Context, item Item) map[string]any {
	if item.Zone == ZonePhoto {
		return nil // The scene has it
	}
	type answer struct {
		name  string
		value any
	}
	answers := make(chan answer, len(item.Widget.Data))
	settings := item.values()
	out := map[string]any{}
	asked := 0
	for name, spec := range item.Widget.Data {
		out[name] = failed
		if given, ok := item.Data[name]; ok {
			out[name] = given
			continue
		}
		if item.NoData {
			continue
		}
		if item.Sample && (spec.From != "photo" || item.Taken == nil) {
			out[name] = item.Widget.Sample.Data[name]
			continue
		}
		asked++
		source := s.own(spec.From, item)
		if source == nil {
			source = s.Sources[spec.From]
		}
		args := map[string]any{}
		for key, arg := range spec.Args {
			if ref, ok := settingRef(arg); ok {
				arg = settings[ref]
			}
			args[key] = arg
		}
		go func() {
			value, err := any(failed), fmt.Errorf("no source %s here", spec.From)
			if source != nil {
				value, err = source(ctx, args, s.Now)
			}
			if err != nil {
				log.Printf("widget %s: %s: %v", item.Widget.ID, name, err)
				value = failed
			}
			answers <- answer{name, value}
		}()
	}
	for range asked {
		select {
		case a := <-answers:
			out[a.name] = a.value
		case <-ctx.Done():
			log.Printf("widget %s: gave up waiting for its data", item.Widget.ID)
			return out
		}
	}
	return out
}

// values are an item's settings, with the defaults of those not set.
func (i *Item) values() map[string]any {
	out := map[string]any{}
	set := i.Settings
	if i.Sample {
		// With the look it has already
		set = maps.Clone(i.Widget.Sample.Settings)
		if set == nil {
			set = map[string]any{}
		}
		maps.Copy(set, i.Settings)
	}
	for _, setting := range i.Widget.Settings {
		if v, ok := set[setting.Key]; ok {
			out[setting.Key] = v
		} else if setting.Default != nil {
			out[setting.Key] = setting.Default
		}
	}
	return out
}

// allData fetches for all items at once.
func (s *Scene) allData(ctx context.Context) []map[string]any {
	out := make([]map[string]any, len(s.Items))
	var wg sync.WaitGroup
	for i, item := range s.Items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = s.data(ctx, item)
		}()
	}
	wg.Wait()
	return out
}
