package imageops

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A PNG header declaring w x h; the decoder would allocate for all of it.
func bombPNG(w, h uint32) []byte {
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2 // 8-bit RGB
	binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestDecodeRefusesTooManyPixels(t *testing.T) {
	_, _, err := Decode(bytes.NewReader(bombPNG(30000, 30000)))
	assert.True(t, errors.Is(err, ErrImageTooLarge), "%v", err)
}

func TestDecodeRefusesTooManyBytes(t *testing.T) {
	_, _, err := Decode(bytes.NewReader(make([]byte, MaxImageBytes+1)))
	assert.True(t, errors.Is(err, ErrImageTooLarge), "%v", err)
}

func TestDecodeReadsAnOrdinaryImage(t *testing.T) {
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 30))))
	img, format, err := Decode(&b)
	require.NoError(t, err)
	assert.Equal(t, "png", format)
	assert.Equal(t, image.Rect(0, 0, 40, 30), img.Bounds())
}
