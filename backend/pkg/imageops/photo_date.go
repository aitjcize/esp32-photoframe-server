package imageops

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ParsePhotoDate accepts an explicit capture timestamp, never a filesystem or
// upload timestamp. Empty means the user deliberately has no capture date.
func ParsePhotoDate(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil || t.Year() < 1 {
		return nil, fmt.Errorf("photo_taken_at must be an RFC3339 capture timestamp")
	}
	return &t, nil
}

// ReadPhotoDate reads the original camera wall clock. An absent, unsupported or
// malformed EXIF date stays unknown. ImageMagick is already a runtime dependency.
func ReadPhotoDate(path string) *time.Time {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "magick", "identify", "-ping", "-format", "%[EXIF:DateTimeOriginal]", path).Output()
	if err != nil {
		return nil
	}
	t, err := time.Parse("2006:01:02 15:04:05", strings.TrimSpace(string(data)))
	if err != nil || t.Year() < 1 {
		return nil
	}
	return &t
}
