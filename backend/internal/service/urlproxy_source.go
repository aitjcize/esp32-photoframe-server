package service

import (
	"fmt"
	"math/rand/v2"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

// urlProxySource is the registry plugin for "Web addresses": pictures at HTTP
// addresses set for the frame, or for its schedule. It stores nothing in the
// images table; one is fetched at request time.
type urlProxySource struct{}

// NewURLProxySource constructs the plugin.
func NewURLProxySource() imagesource.Source {
	return urlProxySource{}
}

func (urlProxySource) Name() string { return model.SourceURLProxy }

func (urlProxySource) Fetch(req *imagesource.Request) (*imagesource.Response, error) {
	if req.Device == nil || len(req.Device.ImageURLs) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	from := req.Device.ImageURLs[rand.IntN(len(req.Device.ImageURLs))]

	resp, err := imageops.Download.Get(from)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", from, err)
	}
	defer resp.Body.Close()

	img, _, err := imageops.Decode(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", from, err)
	}
	return &imagesource.Response{Image: img}, nil
}
