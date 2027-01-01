package widget

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"
	"time"
)

// MaxFile bounds each file of a widget.
const MaxFile = 512 << 10

// Widget is a widget ready to draw.
type Widget struct {
	Manifest
	HTML   string `json:"-"`
	Sample Sample `json:"-"`
	// Made is the same only for the same files
	Made string `json:"-"`
	// It is one of the server's own files, and is trusted more
	shipped bool
}

// Sample is a sample.json: made-up settings and data, for previews and checks.
type Sample struct {
	// When it is, for previews of the widget alone, as SampleTime. Not needed
	Now      string                     `json:"now"`
	Settings map[string]any             `json:"settings"`
	Data     map[string]json.RawMessage `json:"data"`
}

// SampleTime is how a sample.json gives a time.
const SampleTime = "2006-01-02T15:04"

// Load reads the widget in a folder and tells everything wrong with its files.
func Load(folder fs.FS) (*Widget, error) {
	made := sha256.New()
	read := func(name string) ([]byte, error) {
		f, err := folder.Open(name)
		if err != nil {
			return nil, fmt.Errorf("%s: missing or not readable", name)
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if len(raw) > MaxFile {
			return nil, fmt.Errorf("%s: larger than %d KB", name, MaxFile>>10)
		}
		fmt.Fprintln(made, name, len(raw))
		made.Write(raw)
		return raw, nil
	}
	var w Widget
	var errs []error
	if raw, err := read("widget.yaml"); err != nil {
		errs = append(errs, err)
	} else if w.Manifest, err = ParseManifest(raw); err != nil {
		errs = append(errs, fmt.Errorf("widget.yaml: %w", err))
	}
	if raw, err := read("widget.html"); err != nil {
		errs = append(errs, err)
	} else {
		w.HTML = string(raw)
	}
	if raw, err := read("sample.json"); err != nil {
		errs = append(errs, err)
	} else if err := json.Unmarshal(raw, &w.Sample); err != nil {
		errs = append(errs, fmt.Errorf("sample.json: %w", err))
	} else {
		for _, name := range sortedKeys(w.Data) {
			if _, ok := w.Sample.Data[name]; !ok {
				errs = append(errs, fmt.Errorf("sample.json: data has no %s", name))
			}
		}
		for _, name := range sortedKeys(w.Sample.Data) {
			if _, ok := w.Data[name]; !ok {
				errs = append(errs, fmt.Errorf("sample.json: widget.yaml has no data %s", name))
			}
		}
		if _, err := time.Parse(SampleTime, w.Sample.Now); err != nil && w.Sample.Now != "" {
			errs = append(errs, fmt.Errorf("sample.json: now is a time like %s", SampleTime))
		}
		for _, key := range sortedKeys(w.Sample.Settings) {
			if w.Settings.find(key) == nil {
				errs = append(errs, fmt.Errorf("sample.json: widget.yaml has no setting %s", key))
			}
		}
	}
	w.Made = hex.EncodeToString(made.Sum(nil))
	return &w, errors.Join(errs...)
}

//go:embed core
var coreFiles embed.FS

// The widgets that ship with the server.
const (
	Date      = "core/date"
	PhotoDate = "core/photo-date"
	Weather   = "core/weather"
	Calendar  = "core/calendar"
	Photo     = "core/photo"
	// These show Home Assistant
	HAValue    = "core/ha-value"
	HAValues   = "core/ha-values"
	HAChart    = "core/ha-chart"
	HACalendar = "core/ha-calendar"
	HATodo     = "core/ha-todo"
	HACamera   = "core/ha-camera"
)

// coreIDs are in the order they are offered.
var coreIDs = []string{
	Photo, Date, PhotoDate, Weather, Calendar, HAValue, HAValues, HAChart, HACalendar, HATodo, HACamera,
}

var core = sync.OnceValue(func() map[string]*Widget {
	widgets := map[string]*Widget{}
	for _, id := range coreIDs {
		folder, err := fs.Sub(coreFiles, id)
		if err != nil {
			panic(err)
		}
		w, err := Load(folder)
		if err != nil {
			panic(fmt.Sprintf("%s: %v", id, err))
		}
		w.shipped = true
		widgets[id] = w
	}
	return widgets
})

// Find is the widget of that id, or nil.
func Find(id string) *Widget {
	if w := core()[id]; w != nil {
		return w
	}
	if one := library.Load().Find(id); one != nil {
		return one.Widget
	}
	return nil
}

// All are the widgets there are, in the order to offer them.
func All() []*Widget {
	out := make([]*Widget, 0, len(coreIDs))
	for _, id := range coreIDs {
		out = append(out, core()[id])
	}
	for _, one := range library.Load().All() {
		out = append(out, one.Widget)
	}
	return out
}
