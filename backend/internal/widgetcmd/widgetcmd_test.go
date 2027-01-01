package widgetcmd

import (
	"encoding/json"
	"image"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
)

const manifest = `
api: 1
id: ada/hello
name: Hello
version: 1.0.0
sizes: [overlay]
data:
  now: { from: time }
`

func widgetFolder(t *testing.T, manifest, html, sample string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"widget.yaml": manifest, "widget.html": html, "sample.json": sample} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	return dir
}

func run(args ...string) (int, string, string) {
	var out, errOut strings.Builder
	code := Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func needsChrome(t *testing.T) {
	t.Helper()
	if _, ok := launcher.LookPath(); !ok {
		t.Skip("no Chrome/Chromium for the painter")
	}
}

const sample = `{"data":{"now":{"text":"Today"}}}`

func TestWrongCalls(t *testing.T) {
	for _, args := range [][]string{{}, {"draw", "x"}, {"check"}, {"check", "a", "b"}, {"check", "--jsn", "a"}, {"preview", "--json", "a"}} {
		code, out, errOut := run(args...)
		assert.Equal(t, 2, code, args)
		assert.Empty(t, out)
		assert.Contains(t, errOut, "widget check [--json] <folder>")
	}
}

func TestCheckTellsWhatIsWrongWithTheFiles(t *testing.T) {
	code, out, _ := run("check", widgetFolder(t, strings.Replace(manifest, "1.0.0", "1", 1), "", `{"data":{}}`))
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "files: widget.yaml: version:")
	assert.Contains(t, out, "files: sample.json: data has no now")
	code, out, _ = run("preview", t.TempDir())
	assert.Equal(t, 1, code)
	assert.Contains(t, out, "files: widget.yaml: missing")
}

func TestCheckDrawsTheWidget(t *testing.T) {
	needsChrome(t)
	check := func(html string) (ok bool, messages string) {
		code, out, _ := run("check", "--json", widgetFolder(t, manifest, html, sample))
		var got struct {
			ID       string
			OK       bool
			Problems []Problem
		}
		require.NoError(t, json.Unmarshal([]byte(out), &got), out)
		assert.Equal(t, "ada/hello", got.ID)
		assert.Equal(t, got.OK, code == 0)
		for _, p := range got.Problems {
			messages += p.Where + ": " + p.Message + "\n"
		}
		return got.OK, messages
	}
	const good = `<p></p><script>document.querySelector('p').textContent = widget.data.now.text || 'No data'</script>`
	ok, messages := check(good)
	assert.True(t, ok, messages)
	for html, want := range map[string]string{
		`<script>nothing.there()</script>`:               "everywhere: Uncaught ReferenceError",
		`<div></div>`:                                    "shows nothing",
		`<p style="width:350px">Wide</p>`:                "overlay, four-colors-4in, portrait: does not fit: it has 2",
		good + `<img src="https://example.com/x.png">`:   "not allowed: img-src https://example.com/x.png",
		`Hi<script>widget.data.now.text.trim()</script>`: "without its data: Uncaught TypeError",
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			ok, messages := check(html)
			assert.False(t, ok, html)
			assert.Contains(t, messages, want, html)
		})
	}
}

// Without a browser there are no pictures, and no names of some.
func TestPreviewThatCannotDraw(t *testing.T) {
	needsChrome(t)
	t.Setenv("PATH", t.TempDir()) // Without the converter
	code, out, errOut := run("preview", widgetFolder(t, manifest, "Hello", sample))
	assert.Equal(t, 1, code)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "error:")
}

func TestPreviewDrawsEveryView(t *testing.T) {
	needsChrome(t)
	if _, err := exec.LookPath("epaper-image-convert"); err != nil {
		t.Skip("epaper-image-convert is not on PATH")
	}
	dir := widgetFolder(t, manifest, "Hello", sample)
	code, out, errOut := run("preview", dir)
	require.Equal(t, 0, code, errOut)
	files := strings.Fields(out)
	require.Len(t, files, 2*len(service.WidgetPanels))
	for _, file := range files {
		f, err := os.Open(file)
		require.NoError(t, err)
		size, _, err := image.DecodeConfig(f)
		f.Close()
		require.NoError(t, err)
		assert.Equal(t, strings.HasSuffix(file, "landscape.png"), size.Width > size.Height, "%s: upright", file)
	}
	assert.Contains(t, out, filepath.Join(dir, "preview", "overlay_four-grays-7in_portrait.png"))
}

// Compressing white to the panel's range, as for photos, leaves stray dots on
// the paper of a dashboard, which a frame isn't sent.
func TestPreviewKeepsThePaperOfCardsClean(t *testing.T) {
	needsChrome(t)
	if _, err := exec.LookPath("epaper-image-convert"); err != nil {
		t.Skip("epaper-image-convert is not on PATH")
	}
	before := service.WidgetPanels
	service.WidgetPanels = []service.WidgetPanel{{Name: "four-colors-4in", Width: 400, Height: 300, Colors: service.ColorFourInks}}
	defer func() { service.WidgetPanels = before }()
	code, out, errOut := run("preview", widgetFolder(t, strings.Replace(manifest, "[overlay]", "[card]", 1), "Hello", sample))
	require.Equal(t, 0, code, errOut)
	f, err := os.Open(strings.Fields(out)[0])
	require.NoError(t, err)
	defer f.Close()
	img, _, err := image.Decode(f)
	require.NoError(t, err)
	// The lower part of the wide card has nothing in it
	paper := img.At(200, 250)
	for y := 220; y < 280; y++ {
		for x := 20; x < 380; x++ {
			require.Equal(t, paper, img.At(x, y), "%d,%d", x, y)
		}
	}
}
