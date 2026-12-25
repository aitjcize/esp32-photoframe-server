package service

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
)

// The longest sides of what FramePictures scales
const (
	framePictureSide = 400
	framePhotoSide   = 1280
)

// FramePictures keeps a small JPEG of the last picture sent to each frame, so
// that clients can show what is on a frame that sleeps, and the photo it was
// made from, to preview other settings on. Nil keeps none.
type FramePictures struct {
	dir string
	mu  sync.Mutex
	// Removed frames, whose last request may still be at work. Their numbers
	// aren't used again.
	gone map[uint]bool
}

func NewFramePictures(dataDir string) *FramePictures {
	return &FramePictures{dir: filepath.Join(dataDir, "frame_pictures"), gone: map[uint]bool{}}
}

// Path is where the picture of a frame is, if there is one.
func (p *FramePictures) Path(deviceID uint) string {
	return filepath.Join(p.dir, fmt.Sprintf("%d.jpg", deviceID))
}

// PhotoPath is where the photo the picture was made from is, if there is one.
func (p *FramePictures) PhotoPath(deviceID uint) string {
	return filepath.Join(p.dir, fmt.Sprintf("%d-photo.jpg", deviceID))
}

// SentAt is when the kept picture was sent, nil when there is none.
func (p *FramePictures) SentAt(deviceID uint) *time.Time {
	if p == nil {
		return nil
	}
	return writtenAt(p.Path(deviceID))
}

// PhotoAt is the same for its photo.
func (p *FramePictures) PhotoAt(deviceID uint) *time.Time {
	if p == nil {
		return nil
	}
	return writtenAt(p.PhotoPath(deviceID))
}

func writtenAt(path string) *time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	at := info.ModTime().UTC()
	return &at
}

// Keep replaces the picture of a frame and the photo it was made from, both
// JPEGs. A failure is only logged: the frame gets its picture either way.
func (p *FramePictures) Keep(deviceID uint, picture, photo []byte) {
	if p == nil || deviceID == 0 || len(picture) == 0 {
		return
	}
	// Together, for them to be of the same one when two are sent at once
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone[deviceID] {
		return
	}
	if err := p.write(p.Path(deviceID), picture); err != nil {
		log.Printf("device %d: keeping its picture: %v", deviceID, err)
		return
	}
	var err error
	if len(photo) > 0 {
		err = p.write(p.PhotoPath(deviceID), photo)
	}
	if len(photo) == 0 || err != nil {
		// Rather none than that of the picture before
		os.Remove(p.PhotoPath(deviceID))
	}
	if err != nil {
		log.Printf("device %d: keeping its photo: %v", deviceID, err)
	}
}

// SmallPicture is img as Keep takes a picture, for one without a thumbnail.
func SmallPicture(img image.Image) []byte { return jpegWithin(img, framePictureSide) }

// SmallPhoto is img as Keep takes a photo: as it is without the frame's date,
// weather and events. Made early, it saves holding on to the whole photo.
func SmallPhoto(img image.Image) []byte { return jpegWithin(img, framePhotoSide) }

// jpegWithin is img with its longest side at most side, nil if that fails.
func jpegWithin(img image.Image, side int) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if long := max(w, h); long > side {
		w, h = max(1, w*side/long), max(1, h*side/long)
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 85}); err != nil {
		log.Printf("Making a picture small: %v", err)
		return nil
	}
	return buf.Bytes()
}

// Forget drops the picture of a removed frame, and any still to come.
func (p *FramePictures) Forget(deviceID uint) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gone[deviceID] = true
	for _, path := range []string{p.Path(deviceID), p.PhotoPath(deviceID)} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Printf("device %d: removing its picture: %v", deviceID, err)
		}
	}
}

func (p *FramePictures) write(path string, jpg []byte) error {
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	// Renamed into place: a reader never sees half a picture
	tmp, err := os.CreateTemp(p.dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(jpg)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
