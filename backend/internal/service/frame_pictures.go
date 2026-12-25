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

// framePictureSide is the longest side of a picture FramePictures scales.
const framePictureSide = 400

// FramePictures keeps a small JPEG of the last picture sent to each frame, so
// that clients can show what is on a frame that sleeps. Nil keeps none.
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

// SentAt is when the kept picture was sent, nil when there is none.
func (p *FramePictures) SentAt(deviceID uint) *time.Time {
	if p == nil {
		return nil
	}
	info, err := os.Stat(p.Path(deviceID))
	if err != nil {
		return nil
	}
	at := info.ModTime().UTC()
	return &at
}

// Keep replaces the picture of a frame. A failure is only logged: the frame
// gets its picture either way.
func (p *FramePictures) Keep(deviceID uint, jpg []byte) {
	if p == nil || deviceID == 0 || len(jpg) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone[deviceID] {
		return
	}
	if err := p.write(deviceID, jpg); err != nil {
		log.Printf("device %d: keeping its picture: %v", deviceID, err)
	}
}

// KeepImage is Keep for a picture that has no thumbnail yet.
func (p *FramePictures) KeepImage(deviceID uint, img image.Image) {
	if p == nil {
		return
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if long := max(w, h); long > framePictureSide {
		w, h = max(1, w*framePictureSide/long), max(1, h*framePictureSide/long)
	}
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: 85}); err != nil {
		log.Printf("device %d: scaling its picture: %v", deviceID, err)
		return
	}
	p.Keep(deviceID, buf.Bytes())
}

// Forget drops the picture of a removed frame, and any still to come.
func (p *FramePictures) Forget(deviceID uint) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gone[deviceID] = true
	if err := os.Remove(p.Path(deviceID)); err != nil && !os.IsNotExist(err) {
		log.Printf("device %d: removing its picture: %v", deviceID, err)
	}
}

func (p *FramePictures) write(deviceID uint, jpg []byte) error {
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
	return os.Rename(tmp.Name(), p.Path(deviceID))
}
