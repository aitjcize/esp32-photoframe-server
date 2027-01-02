package widget

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"sync"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/faces"
)

// Prepared is a photo that is drawn again and again, for previews. What takes
// long is worked out once.
type Prepared struct {
	image.Image
	faces func() []faces.Face
	jpeg  func() (string, error)
}

func Prepare(photo image.Image) *Prepared {
	return &Prepared{
		Image: photo,
		faces: sync.OnceValue(func() []faces.Face { return faces.Detect(photo) }),
		jpeg:  sync.OnceValues(func() (string, error) { return JPEGOf(photo) }),
	}
}

// FacesIn finds the faces in a photo, the largest first.
func FacesIn(photo image.Image) []faces.Face {
	if p, ok := photo.(*Prepared); ok {
		return p.faces()
	}
	return faces.Detect(photo)
}

// JPEGOf is a photo as a JPEG in base64.
func JPEGOf(photo image.Image) (string, error) {
	if p, ok := photo.(*Prepared); ok {
		return p.jpeg()
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, photo, &jpeg.Options{Quality: 92}); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
