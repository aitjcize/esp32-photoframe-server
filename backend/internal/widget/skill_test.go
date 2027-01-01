package widget

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const widgetSkill = "../../../skills/photoframe-widgets/"

// What agents read names everything there is, so that it grows along.
func TestFormatIsWrittenDown(t *testing.T) {
	raw, err := os.ReadFile(widgetSkill + "WIDGET_FORMAT.md")
	require.NoError(t, err)
	told := string(raw)
	for from, args := range sources {
		if from == FromPhotos {
			continue // For core/photo only
		}
		assert.Contains(t, told, "| `"+from+"`")
		for arg := range args {
			assert.Contains(t, told, "`"+arg+"`", from)
		}
	}
	for _, kind := range settingTypes {
		if kind != TypePhotos {
			assert.Contains(t, told, "| `"+kind+"`")
		}
	}
	for _, name := range append(append(append([]string{}, Icons...), Sizes...), Colors...) {
		assert.Contains(t, told, "`"+name+"`")
	}
	scene := SampleScene(Find("core/date"), SizeCard, 800, 480, InksGray, false)
	for _, one := range scene.variables(scene.Items[0]) {
		assert.Contains(t, told, "`--"+one[0]+"`")
	}
	for _, one := range scene.textSizes(false, 1) {
		assert.Contains(t, told, one[1], "%s on 800x480", one[0])
	}
}

// What they start from is a widget that can be installed.
func TestExamplesOfTheSkill(t *testing.T) {
	folders, err := filepath.Glob(widgetSkill + "examples/*")
	require.NoError(t, err)
	require.Len(t, folders, 3)
	for _, folder := range folders {
		files, err := FilesIn(os.DirFS(folder))
		require.NoError(t, err)
		w, err := Check(files)
		require.NoError(t, err, folder)
		assert.Equal(t, Local+"/"+filepath.Base(folder), w.ID)
	}
}
