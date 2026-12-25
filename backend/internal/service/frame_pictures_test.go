package service

import (
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A frame's fetch can outlast the frame: what it was sent is not kept.
func TestFramePicturesStayForgotten(t *testing.T) {
	p := NewFramePictures(t.TempDir())
	p.Keep(4, []byte("jpg"), []byte("photo"))
	assert.NotNil(t, p.SentAt(4))
	p.Forget(4)
	p.Keep(4, []byte("late"), []byte("photo"))
	assert.Nil(t, p.SentAt(4))
	assert.Nil(t, p.PhotoAt(4))
	p.Keep(5, []byte("jpg"), []byte("photo"))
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
			p.Keep(4, []byte{byte(i)}, []byte{byte(i)})
		}()
	}
	sent.Wait()
	picture, err := os.ReadFile(p.Path(4))
	require.NoError(t, err)
	photo, err := os.ReadFile(p.PhotoPath(4))
	require.NoError(t, err)
	assert.Equal(t, picture, photo)

	p.Keep(4, []byte("jpg"), nil)
	assert.NotNil(t, p.SentAt(4))
	assert.Nil(t, p.PhotoAt(4))
}
