package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"strings"

	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// servedImageID returns the X-Image-Id token for a frame built from these
// library photos (in serve order), or "" when it has no stable identity.
func servedImageID(images []model.Image) string {
	if len(images) == 0 {
		return ""
	}
	keys := make([]string, len(images))
	for i, img := range images {
		// The source's own id survives a resync; the row id is the fallback.
		if img.ExternalID != "" {
			var conn uint
			if img.ConnectionID != nil {
				conn = *img.ConnectionID
			}
			keys[i] = fmt.Sprintf("%s/%d/%s", img.Source, conn, img.ExternalID)
		} else {
			keys[i] = fmt.Sprintf("%s#%d", img.Source, img.ID)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(keys, "\n")))
	return hex.EncodeToString(sum[:8])
}

// lookupServedImageID loads the served rows and derives their X-Image-Id.
func lookupServedImageID(db *gorm.DB, ids []uint) string {
	if len(ids) == 0 {
		return ""
	}
	var rows []model.Image
	if err := db.Unscoped().Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return ""
	}
	byID := make(map[uint]model.Image, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	ordered := make([]model.Image, 0, len(ids))
	for _, id := range ids {
		r, ok := byID[id]
		if !ok {
			return ""
		}
		ordered = append(ordered, r)
	}
	return servedImageID(ordered)
}

// pictureTag is the ETag of a picture made from img with these converter
// options, "" if it can't be told.
func pictureTag(img image.Image, options map[string]string) string {
	var drawn bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&drawn, img); err != nil {
		return ""
	}
	// Printed sorted by key
	sum := sha256.Sum256(append(drawn.Bytes(), fmt.Sprint(options)...))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}
