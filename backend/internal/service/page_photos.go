package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/draw"
	"image/jpeg"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/faces"
)

// PhotoChoice is where a photo on a page is from, as a frame's own source is
// set.
type PhotoChoice struct {
	Source        string   `json:"source"`
	ConnectionID  *uint    `json:"connection_id,omitempty"`
	AlbumIDs      []uint   `json:"album_ids,omitempty"`
	RotationOrder string   `json:"rotation_order,omitempty"`
	AIProvider    string   `json:"ai_provider,omitempty"`
	AIModel       string   `json:"ai_model,omitempty"`
	AIPrompt      string   `json:"ai_prompt,omitempty"`
	ImageURLs     []string `json:"image_urls,omitempty"`
}

// errUnfinishedChoice is a source without something it needs.
var errUnfinishedChoice = errors.New("not finished")

func photoChoiceOf(value any) (PhotoChoice, error) {
	var c PhotoChoice
	if err := asJSON(value, &c); err != nil {
		return c, errors.New("the photo source is not valid")
	}
	return c, nil
}

// setting is the choice as an item has it.
func (c PhotoChoice) setting() map[string]any {
	out := map[string]any{}
	_ = asJSON(c, &out)
	return out
}

// check fills in the defaults and drops what the source doesn't use.
func (c *PhotoChoice) check(db *gorm.DB) error {
	if c.Source == model.SourcePage || !model.KnownImageSource(c.Source) {
		return fmt.Errorf("unknown source %q", c.Source)
	}
	conn, err := ImageConnectionFor(db, c.Source, c.ConnectionID)
	if err != nil {
		return err
	}
	c.ConnectionID = conn
	if c.RotationOrder == "" {
		c.RotationOrder = model.RotationRandom
	}
	if model.KnownRotationOrder(c.RotationOrder) == "" {
		return fmt.Errorf("rotation_order must be random, oldest_first or newest_first")
	}
	if len(c.AlbumIDs) > 0 {
		slices.Sort(c.AlbumIDs)
		c.AlbumIDs = slices.Compact(c.AlbumIDs)
		var count int64
		if err := db.Model(&model.Album{}).Where("id IN ? AND source = ?", c.AlbumIDs, c.Source).Count(&count).Error; err != nil {
			return err
		}
		if int(count) != len(c.AlbumIDs) {
			return fmt.Errorf("an album is not of this source")
		}
		// Clients remember those picked of another account
		if conn != nil {
			if err := db.Model(&model.Album{}).Where("id IN ? AND connection_id = ?", c.AlbumIDs, *conn).
				Order("id").Pluck("id", &c.AlbumIDs).Error; err != nil {
				return err
			}
		}
	}
	if c.Source != model.SourceAIGeneration {
		c.AIProvider, c.AIModel, c.AIPrompt = "", "", ""
	} else {
		ai, err := ScheduleAI{Provider: c.AIProvider, Model: c.AIModel, Prompt: c.AIPrompt}.checked()
		if err != nil {
			return err
		}
		if ai.Prompt == "" {
			return fmt.Errorf("%w: enter a prompt", errUnfinishedChoice)
		}
		c.AIProvider, c.AIModel, c.AIPrompt = ai.Provider, ai.Model, ai.Prompt
	}
	urls, err := model.CheckedURLs(c.ImageURLs)
	if err != nil {
		return err
	}
	c.ImageURLs = urls
	if c.Source != model.SourceURLProxy {
		c.ImageURLs = nil
	} else if len(urls) == 0 {
		return fmt.Errorf("%w: enter a web address", errUnfinishedChoice)
	}
	return nil
}

const roundPrefix = "page-"

// round names the round of a photo on a page (DeviceRoundImage.ScheduleID):
// another choice starts a new one.
func (c PhotoChoice) round(page uint) string {
	raw, _ := json.Marshal(c)
	sum := fnv.New32a()
	_, _ = sum.Write(raw)
	return fmt.Sprintf("%s%d-%08x", roundPrefix, page, sum.Sum32())
}

// roundsOf matches the rounds of all photos on a page.
func roundsOf(page uint) string { return fmt.Sprintf("%s%d-%%", roundPrefix, page) }

// frame is the frame as a photo source sees it: with this choice in place of
// its own source.
func (c PhotoChoice) frame(of model.Device, page uint) *model.Device {
	of.Source, of.ImageConnectionID, of.RotationOrder = c.Source, c.ConnectionID, c.RotationOrder
	albums := append([]uint{}, c.AlbumIDs...)
	of.PageAlbums, of.ScheduleID = &albums, c.round(page)
	of.AIProvider, of.AIModel, of.AIPrompt = c.AIProvider, c.AIModel, c.AIPrompt
	of.ImageURLs = c.ImageURLs
	of.ShowPhotoDate = true
	return &of
}

// RecentlyServed are the photos a frame showed last, not to repeat them.
func RecentlyServed(db *gorm.DB, deviceID uint) []uint {
	var ids []uint
	db.Model(&model.DeviceHistory{}).Where("device_id = ?", deviceID).
		Order("served_at desc").Limit(historyKept).Pluck("image_id", &ids)
	return ids
}

// PagePainted is a page drawn for a frame.
type PagePainted struct {
	Image  image.Image
	Record func() // Stores which photos the frame got
}

// ErrNoPhotoChosen is a page around a photo, on a frame that has none for it.
var ErrNoPhotoChosen = errors.New("choose where the photo of the page is from")

// PaintPage draws a page as a frame has it, with other photos than last time.
// A photo in pic, one sent to the frame, is the one the page is around.
func (p *PagePainter) PaintPage(ctx context.Context, stored *model.Page, frame model.Device, pic PagePicture) (PagePainted, error) {
	page := WidgetPage(stored).Turned(pic.Width, pic.Height)
	if widget.HasPhoto(page.Layout) && pic.Photo == nil && !slices.ContainsFunc(page.Items, func(i widget.Item) bool { return i.Zone == widget.ZonePhoto }) {
		return PagePainted{}, ErrNoPhotoChosen
	}
	var record []func()
	exclude := RecentlyServed(p.db, frame.ID)
	for i := range page.Items {
		item := &page.Items[i]
		if item.Widget.ID != widget.Photo {
			continue
		}
		if item.Zone == widget.ZonePhoto && pic.Photo != nil {
			sent := imagesource.Response{Image: pic.Photo, PhotoTakenAt: pic.Taken.At, PhotoDateLocal: pic.Taken.Local}
			if err := place(item, &sent, &pic, true); err != nil {
				return PagePainted{}, err
			}
			continue
		}
		choice, err := photoChoiceOf(item.Settings["photos"])
		var got *imagesource.Response
		if err == nil {
			w, h := shapeOf(page, i, pic)
			if choice.Source == model.SourceFractal || choice.Source == model.SourceDLA {
				w, h = pic.Width, pic.Height // They go on from the frame's last one
			}
			of := choice.frame(frame, stored.ID)
			of.EnableCollage = of.EnableCollage && item.Zone == widget.ZonePhoto
			got, err = p.fetchPhoto(choice, of, w, h, exclude)
		}
		if err != nil {
			if item.Zone == widget.ZonePhoto {
				return PagePainted{}, err // Nothing to put the others on
			}
			log.Printf("page %d: no photo: %v", stored.ID, err)
			item.Data = map[string]any{"photo": map[string]string{"error": "not available"}}
			continue
		}
		exclude = append(exclude, got.ImageIDs...)
		if ids := got.ImageIDs; len(ids) > 0 {
			record = append(record, func() {
				if err := RecordServedWithCursor(p.db, frame.ID, choice.round(stored.ID), ids, got.CursorID); err != nil {
					log.Printf("page %d: %v", stored.ID, err)
				}
			})
		}
		if err := place(item, got, &pic, !got.SkipPostProcessing); err != nil {
			return PagePainted{}, err
		}
	}
	img, err := p.Paint(ctx, page, pic)
	return PagePainted{Image: img, Record: func() {
		for _, one := range record {
			one()
		}
	}}, err
}

// shapeOf is about the size of the space for a photo.
func shapeOf(page widget.Page, item int, pic PagePicture) (int, int) {
	if page.Items[item].Zone == widget.ZonePhoto {
		return pic.Width, pic.Height
	}
	scene := widget.Scene{Page: page, Width: pic.Width, Height: pic.Height}
	return scene.CardShape(item)
}

func (p *PagePainter) fetchPhoto(choice PhotoChoice, frame *model.Device, w, h int, exclude []uint) (*imagesource.Response, error) {
	if p.sources == nil || !p.sources.Has(choice.Source) {
		return nil, fmt.Errorf("no source %q", choice.Source)
	}
	orientation := "" // Any, in a square
	if w*5 >= h*6 {
		orientation = "landscape"
	} else if h*5 >= w*6 {
		orientation = "portrait"
	}
	frame.Width, frame.Height, frame.Orientation = w, h, orientation
	return p.sources.Fetch(choice.Source, &imagesource.Request{
		Device: frame, Source: choice.Source, Width: w, Height: h, NativeWidth: w, NativeHeight: h,
		Orientation: orientation, ExcludeIDs: exclude,
	})
}

// place puts a photo on the page: below the widgets, or in its card.
func place(item *widget.Item, got *imagesource.Response, pic *PagePicture, tone bool) error {
	photo := covering(got.Image, pic.Width, pic.Height)
	if tone && pic.Tone != nil {
		toned, err := pic.Tone(photo)
		if err != nil {
			return err
		}
		photo = toned
	}
	if item.Zone == widget.ZonePhoto {
		pic.Photo = photo
		pic.Taken = PhotoTaken{At: got.PhotoTakenAt, Local: got.PhotoDateLocal}
		return nil
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, photo, &jpeg.Options{Quality: 92}); err != nil {
		return err
	}
	size := photo.Bounds()
	data := map[string]any{
		"image": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg.Bytes()),
		"width": size.Dx(), "height": size.Dy(),
	}
	if keep, ok := faces.Subject(faces.Detect(photo), size.Dx(), size.Dy(), pic.Width, pic.Height); ok {
		data["keep"] = map[string]float64{"x": keep.X, "y": keep.Y, "w": keep.W, "h": keep.H}
	}
	item.Data = map[string]any{"photo": data}
	return nil
}

// covering is the photo no larger than it has to be to fill w × h.
func covering(photo image.Image, w, h int) image.Image {
	size := photo.Bounds()
	if size.Empty() {
		return photo
	}
	scale := max(float64(w)/float64(size.Dx()), float64(h)/float64(size.Dy()))
	if scale >= 1 {
		return photo
	}
	out := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(size.Dx())*scale+0.5)), max(1, int(float64(size.Dy())*scale+0.5))))
	xdraw.CatmullRom.Scale(out, out.Bounds(), photo, size, draw.Src, nil)
	return out
}

const (
	previewPhotoKept = 10 * time.Minute
	maxPreviewPhotos = 24
)

// previewPhotos keeps the photos of previews for a while: a preview is drawn
// again for each change made to a page.
type previewPhotos struct {
	mu   sync.Mutex
	kept map[string]*previewPhoto
}

type previewPhoto struct {
	at   time.Time
	once sync.Once
	got  *imagesource.Response
	err  error
}

func (c *previewPhotos) get(key string, fetch func() (*imagesource.Response, error)) (*imagesource.Response, error) {
	c.mu.Lock()
	one := c.kept[key]
	if one == nil || time.Since(one.at) > previewPhotoKept {
		if c.kept == nil {
			c.kept = map[string]*previewPhoto{}
		}
		oldest := ""
		for k, v := range c.kept {
			if oldest == "" || v.at.Before(c.kept[oldest].at) {
				oldest = k
			}
		}
		if len(c.kept) >= maxPreviewPhotos {
			delete(c.kept, oldest)
		}
		one = &previewPhoto{at: time.Now()}
		c.kept[key] = one
	}
	c.mu.Unlock()
	one.once.Do(func() { one.got, one.err = fetch() })
	if one.err != nil {
		// Asked again next time
		c.mu.Lock()
		if c.kept[key] == one {
			delete(c.kept, key)
		}
		c.mu.Unlock()
	}
	return one.got, one.err
}

// samplesOnly are sources a preview doesn't ask: one costs money, and the
// others move a frame's own picture on.
var samplesOnly = []string{model.SourceAIGeneration, model.SourceFractal, model.SourceDLA}

// previewPhotosOf puts photos on a page for a preview, without counting them
// as shown: an example where there is none to be had.
func (p *PagePainter) previewPhotosOf(page *widget.Page, pic *PagePicture) {
	seen := map[string]int{}
	for i := range page.Items {
		item := &page.Items[i]
		if item.Widget.ID != widget.Photo {
			continue
		}
		choice, err := photoChoiceOf(item.Settings["photos"])
		if err == nil && choice.Source != "" && !slices.Contains(samplesOnly, choice.Source) {
			w, h := shapeOf(*page, i, *pic)
			raw, _ := json.Marshal(choice)
			// Two of the same are two photos
			seen[string(raw)]++
			key := strings.Join([]string{string(raw), fmt.Sprint(w, h, seen[string(raw)])}, "|")
			var got *imagesource.Response
			got, err = p.previews.get(key, func() (*imagesource.Response, error) {
				got, err := p.fetchPhoto(choice, choice.frame(model.Device{}, 0), w, h, nil)
				if err != nil {
					return nil, err
				}
				got.Image, got.First = covering(got.Image, pic.Width, pic.Height), nil
				return got, nil
			})
			if err == nil {
				err = place(item, got, pic, false)
			}
			if err == nil {
				continue
			}
			log.Printf("preview of a page: no photo: %v", err)
		}
		if item.Zone == widget.ZonePhoto {
			pic.Photo = widget.SamplePhoto()
			taken := time.Now().AddDate(-1, -2, -3)
			pic.Taken = PhotoTaken{At: &taken, Local: true}
		} else {
			item.Sample = true
		}
	}
}
