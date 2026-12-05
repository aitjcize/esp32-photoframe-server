package service

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaterialFontPathsTriesTheOverrideFirst(t *testing.T) {
	docker := "/usr/share/fonts/material/MaterialSymbolsOutlined.ttf"
	assert.Equal(t, docker, materialFontPaths("")[0])
	paths := materialFontPaths("/dev/fonts/icons.ttf")
	assert.Equal(t, "/dev/fonts/icons.ttf", paths[0])
	assert.Equal(t, docker, paths[1])
}

// #71: make dev keeps the font outside the Docker paths
func TestLoadFontBase64ReadsTheFirstFontThatExists(t *testing.T) {
	dir := t.TempDir()
	font := filepath.Join(dir, "MaterialSymbolsOutlined.ttf")
	require.NoError(t, os.WriteFile(font, []byte("font bytes"), 0o644))

	got := loadFontBase64([]string{filepath.Join(dir, "missing.ttf"), font})
	assert.Equal(t, base64.StdEncoding.EncodeToString([]byte("font bytes")), got)
}

func TestLoadFontBase64WithNoFontIsEmpty(t *testing.T) {
	assert.Empty(t, loadFontBase64([]string{filepath.Join(t.TempDir(), "missing.ttf")}))
}
