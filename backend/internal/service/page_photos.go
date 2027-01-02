package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/draw"
	"log"
	"slices"
	"strings"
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
	Collage       bool     `json:"collage,omitempty"` // Two that fill its space together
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
	c.Collage = false // Of the same photos
	c.AlbumIDs = slices.Sorted(slices.Values(c.AlbumIDs))
	raw, _ := json.Marshal(c)
	sum := fnv.New32a()
	_, _ = sum.Write(raw)
	return fmt.Sprintf("%s%d-%08x", roundPrefix, page, sum.Sum32())
}

// KeepRounds has frames go on with their photos where they were when those
// moved to a page: a migration can't name the rounds.
func KeepRounds(db *gorm.DB) error {
	var setups []model.PageSetup
	if err := db.Find(&setups).Error; err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, s := range setups {
			choice, err := photoChoiceOf(s.Spots["photo"].Settings["photos"])
			if err != nil || choice.Source == "" {
				continue
			}
			// Two schedules with the same photos go on from the later one
			if err := tx.Exec(`INSERT INTO device_round_images (device_id, schedule_id, image_id, served_at)
				SELECT device_id, ?, image_id, served_at FROM device_round_images WHERE device_id = ? AND schedule_id = ?
				ON CONFLICT (device_id, schedule_id, image_id) DO UPDATE SET served_at = max(served_at, excluded.served_at)`,
				choice.round(s.PageID), s.DeviceID, s.ScheduleID).Error; err != nil {
				return err
			}
		}
		return nil
	})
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
	of.EnableCollage = c.Collage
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
// A photo in pic is one sent to the frame: it takes the place it is for.
func (p *PagePainter) PaintPage(ctx context.Context, stored *model.Page, frame model.Device, pic PagePicture) (PagePainted, error) {
	page := WidgetPage(stored).Turned(pic.Width, pic.Height)
	sent := imagesource.Response{Image: pic.Photo, PhotoTakenAt: pic.Taken.At, PhotoDateLocal: pic.Taken.Local}
	if pic.Item != "" {
		pic.Photo, pic.Taken = nil, PhotoTaken{} // Not what the page is around
	}
	if widget.HasPhoto(page.Layout) && pic.Photo == nil && !slices.ContainsFunc(page.Items, func(i widget.Item) bool { return i.Zone == widget.ZonePhoto }) {
		return PagePainted{}, ErrNoPhotoChosen
	}
	var record []func()
	recent := RecentlyServed(p.db, frame.ID)
	var shown []uint // On this page
	shapeOf := p.shapes(ctx, page, pic)
	for i := range page.Items {
		item := &page.Items[i]
		if item.Widget.ID != widget.Photo {
			continue
		}
		if sent.Image != nil && (item.ID == pic.Item || pic.Item == "" && item.Zone == widget.ZonePhoto) {
			if err := place(item, &sent, &pic); err != nil {
				return PagePainted{}, err
			}
			continue
		}
		choice, err := photoChoiceOf(item.Settings["photos"])
		var got *imagesource.Response
		if err == nil {
			w, h := shapeOf(i)
			if choice.Source == model.SourceFractal || choice.Source == model.SourceDLA {
				w, h = pic.Width, pic.Height // They go on from the frame's last one
			}
			of := choice.frame(frame, stored.ID)
			of.PageShown = shown
			got, err = p.fetchPhoto(choice, of, w, h, slices.Concat(recent, shown), false)
		}
		if err != nil {
			if item.Zone == widget.ZonePhoto {
				return PagePainted{}, err // Nothing to put the others on
			}
			log.Printf("page %d: no photo: %v", stored.ID, err)
			item.Data = map[string]any{"photo": map[string]string{"error": "not available"}}
			continue
		}
		shown = append(shown, got.ImageIDs...)
		if ids := got.ImageIDs; len(ids) > 0 {
			record = append(record, func() {
				if err := RecordServedWithCursor(p.db, frame.ID, choice.round(stored.ID), ids, got.CursorID); err != nil {
					log.Printf("page %d: %v", stored.ID, err)
				}
			})
		}
		if err := place(item, got, &pic); err != nil {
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

// mainPhoto is the item a photo sent to a page is shown as: the one the page is
// around, or else the largest. False without any.
func (p *PagePainter) mainPhoto(ctx context.Context, stored *model.Page, pic PagePicture) (string, bool) {
	page := WidgetPage(stored)
	if widget.HasPhoto(page.Layout) {
		for _, item := range page.Items {
			if item.Zone == widget.ZonePhoto {
				return item.ID, true
			}
		}
		return "", true
	}
	var photos []int
	for i, item := range page.Items {
		if item.Widget.ID == widget.Photo {
			photos = append(photos, i)
		}
	}
	if len(photos) == 0 {
		return "", false
	}
	spaces := map[int]widget.Box{}
	if page.Layout == widget.LayoutHTML && len(photos) > 1 {
		spaces = p.spaces(ctx, page, pic)
	}
	main, largest := photos[0], 0.0
	for _, i := range photos {
		area := spaces[i].Width * spaces[i].Height
		if page.Layout != widget.LayoutHTML {
			w, h := shapeOf(page, i, pic)
			area = float64(w * h)
		}
		if area > largest {
			main, largest = i, area
		}
	}
	return page.Items[main].ID, true
}

// spaces are what the items of a page of HTML get, laid out with examples.
func (p *PagePainter) spaces(ctx context.Context, page widget.Page, pic PagePicture) map[int]widget.Box {
	page.Items = slices.Clone(page.Items)
	for i := range page.Items {
		page.Items[i].Sample = true // Nothing is fetched twice
	}
	boxes, err := p.painter.Boxes(ctx, p.scene(ctx, page, pic))
	if err != nil {
		log.Printf("page: no space measured for its photos: %v", err)
	}
	out := map[int]widget.Box{}
	for _, box := range boxes {
		if box.Item >= 0 && box.Width >= 1 && box.Height >= 1 {
			out[box.Item] = box
		}
	}
	return out
}

// shapes tells about the size of the space for each photo. In HTML that is not
// known before it is laid out, which is only done for a collage: it is made for
// its space.
func (p *PagePainter) shapes(ctx context.Context, page widget.Page, pic PagePicture) func(item int) (int, int) {
	isCollage := func(i widget.Item) bool {
		choice, err := photoChoiceOf(i.Settings["photos"])
		return i.Widget.ID == widget.Photo && err == nil && choice.Collage
	}
	measured := map[int]widget.Box{}
	if page.Layout == widget.LayoutHTML && slices.ContainsFunc(page.Items, isCollage) {
		for i, box := range p.spaces(ctx, page, pic) {
			if isCollage(page.Items[i]) {
				measured[i] = box
			}
		}
	}
	return func(item int) (int, int) {
		if box, ok := measured[item]; ok {
			return int(box.Width + 0.5), int(box.Height + 0.5)
		}
		return shapeOf(page, item, pic)
	}
}

// shapeOf is about the size of the space for a photo, as far as it is known
// without the page.
func shapeOf(page widget.Page, item int, pic PagePicture) (int, int) {
	if page.Items[item].Zone == widget.ZonePhoto {
		return pic.Width, pic.Height
	}
	if page.Layout == widget.LayoutHTML {
		// Not known before it is laid out. One photo alone is likely the
		// whole picture, several can have any shape.
		if count := len(slices.DeleteFunc(slices.Clone(page.Items), func(i widget.Item) bool { return i.Widget.ID != widget.Photo })); count > 1 {
			side := max(pic.Width, pic.Height)
			return side, side
		}
		return pic.Width, pic.Height
	}
	scene := widget.Scene{Page: page, Width: pic.Width, Height: pic.Height}
	return scene.CardShape(item)
}

func (p *PagePainter) fetchPhoto(choice PhotoChoice, frame *model.Device, w, h int, exclude []uint, preview bool) (*imagesource.Response, error) {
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
	// Two would each have less of a square than one
	frame.EnableCollage = frame.EnableCollage && orientation != ""
	return p.sources.Fetch(choice.Source, &imagesource.Request{
		Device: frame, Source: choice.Source, Width: w, Height: h, NativeWidth: w, NativeHeight: h,
		Orientation: orientation, ExcludeIDs: exclude, Preview: preview,
	})
}

// place puts a photo on the page: below the widgets, or in its card.
func place(item *widget.Item, got *imagesource.Response, pic *PagePicture) error {
	photo := covering(got.Image, pic.Width, pic.Height)
	if item.Zone == widget.ZonePhoto {
		pic.Photo = photo
		pic.Taken = PhotoTaken{At: got.PhotoTakenAt, Local: got.PhotoDateLocal}
		return nil
	}
	item.Taken, item.TakenLocal = got.PhotoTakenAt, got.PhotoDateLocal
	if pic.Taken.At == nil {
		pic.Taken = PhotoTaken{At: got.PhotoTakenAt, Local: got.PhotoDateLocal} // Of the first
	}
	jpeg, err := widget.JPEGOf(photo)
	if err != nil {
		return err
	}
	size := photo.Bounds()
	data := map[string]any{
		"image": "data:image/jpeg;base64," + jpeg,
		"width": size.Dx(), "height": size.Dy(),
	}
	// A collage has its faces in view, and the shape of its space
	if len(got.ImageIDs) > 1 {
		item.Data = map[string]any{"photo": data}
		return nil
	}
	if keep, ok := faces.Subject(widget.FacesIn(photo), size.Dx(), size.Dy(), pic.Width, pic.Height); ok {
		data["keep"] = map[string]float64{"x": keep.X, "y": keep.Y, "w": keep.W, "h": keep.H}
	}
	item.Data = map[string]any{"photo": data}
	return nil
}

// covering is the photo no larger than it has to be to fill w × h.
func covering(photo image.Image, w, h int) image.Image {
	if _, done := photo.(*widget.Prepared); done {
		return photo
	}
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

// samplesOnly are sources a preview doesn't ask: one costs money, and the
// others move a frame's own picture on.
var samplesOnly = []string{model.SourceAIGeneration, model.SourceFractal, model.SourceDLA}

// previewPhotosOf puts photos on a page for a preview, without counting them
// as shown: an example where there is none to be had. Only for the one chosen
// that is an error.
func (p *PagePainter) previewPhotosOf(ctx context.Context, page *widget.Page, pic *PagePicture) (all bool, err error) {
	all = true
	seen := map[string]int{}
	var shown []uint // On this page
	chosen := func() (*imagesource.Response, error) {
		return p.previewPhotos.get(fmt.Sprint("chosen ", pic.Chosen.Key, " ", pic.Width, pic.Height), func() (*imagesource.Response, error) {
			photo, taken, err := pic.Chosen.Load()
			if err != nil {
				return nil, err
			}
			return &imagesource.Response{Image: widget.Prepare(covering(photo, pic.Width, pic.Height)), PhotoTakenAt: taken.At, PhotoDateLocal: taken.Local}, nil
		})
	}
	if pic.Chosen != nil && pic.Item == "" {
		got, err := chosen()
		if err != nil {
			return false, err
		}
		pic.Photo, pic.Taken = got.Image, PhotoTaken{At: got.PhotoTakenAt, Local: got.PhotoDateLocal}
	}
	shapeOf := p.shapes(ctx, *page, *pic)
	for i := range page.Items {
		item := &page.Items[i]
		if item.Widget.ID != widget.Photo {
			continue
		}
		if pic.Chosen != nil && item.ID == pic.Item {
			got, err := chosen()
			if err == nil {
				err = place(item, got, pic)
			}
			if err != nil {
				return false, err
			}
			continue
		}
		choice, err := photoChoiceOf(item.Settings["photos"])
		if err == nil && choice.Source != "" && !slices.Contains(samplesOnly, choice.Source) {
			w, h := shapeOf(i)
			raw, _ := json.Marshal(choice)
			// Two of the same are two photos
			seen[string(raw)]++
			key := strings.Join([]string{string(raw), fmt.Sprint(w, h, pic.Width, pic.Height, seen[string(raw)])}, "|")
			var got *imagesource.Response
			// Kept: a preview is drawn again for each change to a page
			got, err = p.previewPhotos.get(key, func() (*imagesource.Response, error) {
				of := choice.frame(model.Device{}, 0)
				of.PageShown = shown
				got, err := p.fetchPhoto(choice, of, w, h, nil, true)
				if err != nil {
					return nil, err
				}
				got.Image, got.First = widget.Prepare(covering(got.Image, pic.Width, pic.Height)), nil
				return got, nil
			})
			if err == nil {
				shown = append(shown, got.ImageIDs...)
				err = place(item, got, pic)
			}
			if err == nil {
				continue
			}
			log.Printf("preview of a page: no photo: %v", err)
			all = false
		}
		if item.Zone == widget.ZonePhoto {
			pic.Photo = widget.SamplePhoto()
			taken := time.Now().AddDate(-1, -2, -3)
			pic.Taken = PhotoTaken{At: &taken, Local: true}
		} else {
			item.Sample = true
			taken := time.Now().AddDate(-1, -2, -3)
			item.Taken, item.TakenLocal = &taken, true
			if page.Layout == widget.LayoutHTML && pic.Taken.At == nil {
				pic.Taken = PhotoTaken{At: &taken, Local: true}
			}
		}
	}
	return all, nil
}
