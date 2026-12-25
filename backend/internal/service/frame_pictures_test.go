package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A frame's fetch can outlast the frame: what it was sent is not kept.
func TestFramePicturesStayForgotten(t *testing.T) {
	p := NewFramePictures(t.TempDir())
	p.Keep(4, []byte("jpg"))
	assert.NotNil(t, p.SentAt(4))
	p.Forget(4)
	p.Keep(4, []byte("late"))
	assert.Nil(t, p.SentAt(4))
	p.Keep(5, []byte("jpg"))
	assert.NotNil(t, p.SentAt(5))
}
