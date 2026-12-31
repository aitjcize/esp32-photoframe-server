package service

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A frame's fetch can outlast the frame: what it was sent is not kept.
func TestFramePicturesStayForgotten(t *testing.T) {
	p := NewFramePictures(t.TempDir())
	p.Keep(4, []byte("jpg"), []byte("large"), []byte("photo"))
	assert.NotNil(t, p.SentAt(4))
	p.Forget(4)
	p.Keep(4, []byte("late"), []byte("large"), []byte("photo"))
	assert.Nil(t, p.SentAt(4))
	assert.Nil(t, p.PhotoAt(4))
	assert.NoFileExists(t, p.LargePath(4))
	p.Keep(5, []byte("jpg"), []byte("large"), []byte("photo"))
	assert.NotNil(t, p.SentAt(5))
}

// The photo is always the one of the picture, or there is none.
func TestFramePicturesKeepAPhotoWithItsPicture(t *testing.T) {
	p := NewFramePictures(t.TempDir())
	var sent sync.WaitGroup
	for i := range 40 {
		sent.Add(1)
		go func() {
			defer sent.Done()
			p.Keep(4, []byte{byte(i)}, []byte{byte(i)}, []byte{byte(i)})
		}()
	}
	sent.Wait()
	picture, err := os.ReadFile(p.Path(4))
	require.NoError(t, err)
	photo, err := os.ReadFile(p.PhotoPath(4))
	require.NoError(t, err)
	assert.Equal(t, picture, photo)
	large, err := os.ReadFile(p.LargePath(4))
	require.NoError(t, err)
	assert.Equal(t, picture, large)

	p.Keep(4, []byte("jpg"), nil, nil)
	assert.NotNil(t, p.SentAt(4))
	assert.Nil(t, p.PhotoAt(4))
	assert.NoFileExists(t, p.LargePath(4))
}

func TestThumbnail(t *testing.T) {
	size := func(jpg []byte) [2]int {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
		require.NoError(t, err)
		return [2]int{cfg.Width, cfg.Height}
	}
	large := LargePicture(image.NewRGBA(image.Rect(0, 0, 1200, 1600)))
	assert.Equal(t, [2]int{1200, 1600}, size(large))
	assert.Equal(t, [2]int{300, 400}, size(Thumbnail(large)))
	small := LargePicture(image.NewRGBA(image.Rect(0, 0, 400, 300)))
	assert.Equal(t, small, Thumbnail(small), "not encoded twice")
	assert.Nil(t, Thumbnail(nil))
	assert.Nil(t, Thumbnail([]byte("no picture")))
}

// The large picture can't be the one before the small one next to it, however
// the two are read while others are kept.
func TestTheLargePictureIsNeverTheOneBefore(t *testing.T) {
	p := NewFramePictures(t.TempDir())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 300 {
			one := []byte(strconv.Itoa(i))
			p.Keep(4, one, one, nil)
		}
	}()
	for {
		small, _ := os.ReadFile(p.Path(4))
		large, err := os.ReadFile(p.LargePath(4))
		after, _ := os.ReadFile(p.Path(4))
		if err == nil && bytes.Equal(small, after) {
			require.Equal(t, string(small), string(large))
		}
		select {
		case <-done:
			return
		default:
		}
	}
}
