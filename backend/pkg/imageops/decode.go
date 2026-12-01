package imageops

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"time"
)

// Limits on an image from outside the server (a URL source, Immich,
// Synology, an AI provider, an upload): its encoded size, and its pixel count,
// which is what decoding allocates. A small PNG can declare 30000x30000
// pixels and make the decoder ask for gigabytes. 100 MP leaves room for any
// phone photo.
const (
	MaxImageBytes  = 64 << 20
	MaxImagePixels = 100_000_000
)

// ErrImageTooLarge is returned for an image over MaxImageBytes or MaxImagePixels.
var ErrImageTooLarge = errors.New("image too large")

// Download is the client for fetching images: http.Get has no timeout, and a
// stalled server would hold the request forever.
var Download = &http.Client{Timeout: 60 * time.Second}

// ReadLimited reads r, refusing anything over MaxImageBytes.
func ReadLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxImageBytes {
		return nil, fmt.Errorf("%w: over %d MB", ErrImageTooLarge, MaxImageBytes>>20)
	}
	return data, nil
}

// Decode is image.Decode within MaxImageBytes and MaxImagePixels: the
// dimensions are read from the header before any pixel is allocated.
func Decode(r io.Reader) (image.Image, string, error) {
	data, err := ReadLimited(r)
	if err != nil {
		return nil, "", err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxImagePixels {
		return nil, "", fmt.Errorf("%w: %dx%d", ErrImageTooLarge, cfg.Width, cfg.Height)
	}
	return image.Decode(bytes.NewReader(data))
}
