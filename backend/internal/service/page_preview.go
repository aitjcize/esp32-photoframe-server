package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

const (
	// How long a preview passes for what is there now
	previewFresh = 30 * time.Second
	// What all previews kept may take in memory
	previewRoom = 24 << 20
)

// PagePreview is a page as it would look on a frame.
type PagePreview struct {
	JPEG  []byte
	Boxes []widget.Box
	// Old: drawn a while ago. Ask again for a fresh one.
	Old bool

	at time.Time
	// Without its photo or data: the next one may have it
	missing bool
}

// pagePreviews keeps the previews drawn: one takes a second or more.
type pagePreviews struct {
	mu   sync.Mutex
	kept map[[sha256.Size]byte]PagePreview
}

func previewKey(page widget.Page, pic PagePicture) ([sha256.Size]byte, error) {
	type item struct {
		ID, Zone, Card, Color, Text, Accent, Widget string
		Scale                                       float64
		Settings                                    map[string]any
		Made                                        string // Another version can be installed
	}
	items := []item{}
	for _, one := range page.Items {
		items = append(items, item{one.ID, one.Zone, one.Card, one.Color, one.Text, one.Accent, one.Widget.ID, one.Scale, one.Settings, one.Widget.Made})
	}
	var chosen uint
	if pic.Chosen != nil {
		chosen = pic.Chosen.ID
	}
	asked, err := json.Marshal([]any{page.Layout, page.HTML, page.Vacant, items, pic.Width, pic.Height, pic.DisplayMode, pic.Colors, pic.Examples, pic.Item, chosen, page.Settings})
	return sha256.Sum256(asked), err
}

func (c *pagePreviews) find(key [sha256.Size]byte) (PagePreview, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	one, ok := c.kept[key]
	one.Old = one.missing || time.Since(one.at) > previewFresh
	return one, ok
}

func (c *pagePreviews) add(key [sha256.Size]byte, one PagePreview) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil {
		c.kept = map[[sha256.Size]byte]PagePreview{}
	}
	one.at = time.Now()
	c.kept[key] = one
	for {
		size, first := 0, key
		for k, v := range c.kept {
			size += len(v.JPEG)
			if v.at.Before(c.kept[first].at) {
				first = k
			}
		}
		if size <= previewRoom || first == key {
			return
		}
		delete(c.kept, first)
	}
}

// PreviewPage is a page with the data there is now, and made-up data for
// widgets that still need a setting, or for all with pic.Examples. Without fresh it may be one drawn before.
func (p *PagePainter) PreviewPage(ctx context.Context, page widget.Page, pic PagePicture, fresh bool) (PagePreview, error) {
	page = page.Turned(pic.Width, pic.Height)
	key, err := previewKey(page, pic)
	if err != nil {
		return PagePreview{}, err
	}
	if !fresh {
		if one, ok := p.drawn.find(key); ok {
			return one, nil
		}
	}
	if pic.Examples {
		page.Items = slices.Clone(page.Items)
		for i := range page.Items {
			item := &page.Items[i]
			item.Sample = true
			item.Settings = maps.Clone(item.Settings)
			delete(item.Settings, "photos") // Without any, it has an example
		}
	}
	photos, err := p.previewPhotosOf(ctx, &page, &pic)
	if err != nil {
		return PagePreview{}, err
	}
	for i := range page.Items {
		item := &page.Items[i]
		for _, setting := range item.Widget.Settings {
			_, set := item.Settings[setting.Key]
			if (setting.Required || setting.OfFrame()) && !set && item.Data == nil {
				item.Sample = true
			}
		}
	}
	scene := p.scene(ctx, page, pic)
	// Or each widget would be another one every second
	scene.Now = scene.Now.Truncate(5 * time.Minute)
	// Typing a title doesn't ask for the events again
	scene.Sources["calendar"] = func(ctx context.Context, args map[string]any, now time.Time) (any, error) {
		asked, err := json.Marshal([]any{args["calendar"], now.Location().String(), now.Format(time.DateOnly)})
		if err != nil {
			return nil, err
		}
		return p.previewEvents.get(string(asked), func() (any, error) { return p.events(ctx, args, now) })
	}
	// Nor does a color have Home Assistant read a day's history again
	for from := range p.home.sources() {
		read := scene.Sources[from]
		scene.Sources[from] = func(ctx context.Context, args map[string]any, now time.Time) (any, error) {
			client, err := p.home.connected()
			if err != nil {
				return nil, err
			}
			asked, err := json.Marshal([]any{client.URL, from, args, now})
			if err != nil {
				return nil, err
			}
			get := p.previewHome.get
			if fresh {
				get = p.previewHome.renew
			}
			return get(string(asked), func() (any, error) { return read(ctx, args, now) })
		}
	}
	var one PagePreview
	var whole bool
	if one.JPEG, one.Boxes, whole, err = p.painter.PreviewJPEG(ctx, scene); err != nil {
		return PagePreview{}, err
	}
	one.missing = !whole || !photos
	p.drawn.add(key, one)
	return one, nil
}
