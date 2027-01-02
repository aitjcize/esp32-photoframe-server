package service

import (
	"errors"
	"fmt"
	"image"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

// ErrPhotoMissing is a photo whose file is gone.
var ErrPhotoMissing = errors.New("image file not found on server")

// PhotoFile is the file of a photo, whole, until done is called. One from
// elsewhere is downloaded: from the account it came from, or the web.
func (m *ConnectionManager) PhotoFile(img model.Image) (path string, done func(), err error) {
	var data []byte
	switch {
	case img.Source == model.SourceSynologyPhotos:
		// The Synology photo id lives in ExternalID, matching the serving path.
		var id int
		if id, err = strconv.Atoi(img.ExternalID); err != nil {
			err = fmt.Errorf("invalid synology photo id %q: %v", img.ExternalID, err)
			break
		}
		var from *SynologyService
		if from, err = m.SynologyForImage(img); err == nil {
			data, err = from.DownloadPhoto(id)
		}
	case img.Source == model.SourceImmich:
		var from *ImmichService
		if from, err = m.ImmichForImage(img); err == nil {
			data, err = from.DownloadPhoto(img.ExternalID)
		}
	case img.Source == model.SourceNextcloudMemories:
		var from *NextcloudService
		if from, err = m.NextcloudForImage(img); err == nil {
			data, err = from.DownloadPhoto(img.ExternalID)
		}
	case strings.HasPrefix(img.FilePath, "http://"), strings.HasPrefix(img.FilePath, "https://"):
		// Of a topic (unsplash, pexels)
		data, err = downloadPhoto(img.FilePath)
	default:
		if _, err := os.Stat(img.FilePath); err != nil {
			return "", nil, ErrPhotoMissing
		}
		return img.FilePath, func() {}, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("failed to download %s photo: %w", img.Source, err)
	}
	tmp, err := os.CreateTemp("", "photo_*.jpg")
	if err != nil {
		return "", nil, err
	}
	done = func() { os.Remove(tmp.Name()) }
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		done()
		return "", nil, err
	}
	return tmp.Name(), done, nil
}

// Photo is a photo, whole.
func (m *ConnectionManager) Photo(img model.Image) (image.Image, error) {
	file, done, err := m.PhotoFile(img)
	if err != nil {
		return nil, err
	}
	defer done()
	return decodeFile(file)
}

// PreviewPhoto is Photo for a look at it on a screen: it can be a smaller copy.
func (m *ConnectionManager) PreviewPhoto(img model.Image) (image.Image, error) {
	var photo image.Image
	err := errors.New("no smaller copy")
	switch img.Source {
	case model.SourceImmich:
		var from *ImmichService
		if from, err = m.ImmichForImage(img); err == nil {
			photo, err = from.PreviewImage(img.ExternalID)
		}
	case model.SourceNextcloudMemories:
		var from *NextcloudService
		if from, err = m.NextcloudForImage(img); err == nil {
			photo, err = from.PreviewImage(img.ExternalID)
		}
	}
	if err != nil {
		return m.Photo(img)
	}
	return photo, nil
}

func downloadPhoto(url string) ([]byte, error) {
	resp, err := imageops.Download.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return imageops.ReadLimited(resp.Body)
}
