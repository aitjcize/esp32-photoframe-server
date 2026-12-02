package imagesource

import (
	"errors"
	"image"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubSource struct {
	name string
	img  image.Image
	err  error
	got  *Request
}

func (s *stubSource) Name() string { return s.name }
func (s *stubSource) Fetch(req *Request) (*Response, error) {
	s.got = req
	if s.err != nil {
		return nil, s.err
	}
	return &Response{Image: s.img, ImageIDs: []uint{7}}, nil
}

func TestRegistryRegisterHasNames(t *testing.T) {
	r := NewRegistry()
	assert.False(t, r.Has("fractal"))
	assert.Empty(t, r.Names())

	r.Register(&stubSource{name: "fractal"})
	r.Register(&stubSource{name: "dla"})
	assert.True(t, r.Has("fractal"))
	assert.True(t, r.Has("dla"))
	assert.False(t, r.Has("gallery"))

	names := r.Names()
	sort.Strings(names)
	assert.Equal(t, []string{"dla", "fractal"}, names)
}

func TestRegistryRegisterReplacesSameName(t *testing.T) {
	r := NewRegistry()
	first := &stubSource{name: "x", err: errors.New("first")}
	second := &stubSource{name: "x", img: image.NewGray(image.Rect(0, 0, 1, 1))}
	r.Register(first)
	r.Register(second)
	assert.Len(t, r.Names(), 1)

	resp, err := r.Fetch("x", &Request{Width: 2})
	require.NoError(t, err)
	assert.Equal(t, []uint{7}, resp.ImageIDs)
	assert.Nil(t, first.got)
}

func TestRegistryFetchRoutesAndPropagatesErrors(t *testing.T) {
	r := NewRegistry()
	ok := &stubSource{name: "ok", img: image.NewGray(image.Rect(0, 0, 3, 2))}
	bad := &stubSource{name: "bad", err: errors.New("boom")}
	r.Register(ok)
	r.Register(bad)

	req := &Request{Width: 800, Height: 480, Orientation: "landscape"}
	resp, err := r.Fetch("ok", req)
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 3, 2), resp.Image.Bounds())
	assert.Same(t, req, ok.got, "the request is handed to the source unchanged")

	_, err = r.Fetch("bad", req)
	assert.EqualError(t, err, "boom")

	_, err = r.Fetch("missing", req)
	assert.ErrorContains(t, err, `no source registered for "missing"`)
}
