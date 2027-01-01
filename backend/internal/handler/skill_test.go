package handler

import (
	"encoding/json"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// The skill's script does against this server what the skill says it does.
func TestSkillForPages(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	a := newTestApp(t)
	a.home(map[string]string{})
	script, err := filepath.Abs("../skills/photoframe-pages/scripts/pages.py")
	require.NoError(t, err)
	server := httptest.NewServer(a.e)
	defer server.Close()
	work, config := t.TempDir(), t.TempDir()
	run := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command(python, append([]string{script}, args...)...)
		cmd.Dir, cmd.Stdin = work, strings.NewReader(stdin)
		cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+config, "PHOTOFRAME_URL=", "PHOTOFRAME_TOKEN=", "no_proxy=*")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	ok := func(args ...string) string {
		t.Helper()
		out, err := run("", args...)
		require.NoError(t, err, out)
		return out
	}
	refused := func(want, stdin string, args ...string) {
		t.Helper()
		out, err := run(stdin, args...)
		require.Error(t, err, out)
		assert.Contains(t, out, want)
		assert.NotContains(t, out, "Traceback")
	}

	refused("login", "", "list")
	key := decodeJSON[map[string]string](t, a.admin(http.MethodPost, "/api/auth/tokens", map[string]any{"name": "Agent", "scope": "pages"}))["token"]
	refused("doesn't accept the token", server.URL+"\nwrong\n", "login")
	refused("Can't reach", "http://127.0.0.1:1\n"+key+"\n", "login")
	elsewhere := httptest.NewServer(http.RedirectHandler(server.URL+"/api/pages", http.StatusFound))
	defer elsewhere.Close()
	refused("sent us on", elsewhere.URL+"\n"+key+"\n", "login")
	kept := filepath.Join(config, "photoframe-pages.json")
	assert.NoFileExists(t, kept)
	refused("http:// or https://", strings.TrimPrefix(server.URL, "http://")+"\n"+key+"\n", "login")
	out, err := run(server.URL+"/\n"+key+"\n", "login")
	require.NoError(t, err, out)
	assert.NotContains(t, out, key)
	info, err := os.Stat(kept)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	assert.Contains(t, ok("widgets"), "core/ha-chart")
	assert.Contains(t, ok("widgets"), "entity: chosen on each frame (an entity)")
	page := filepath.Join(work, "hall.html")
	write := func(html string) { require.NoError(t, os.WriteFile(page, []byte(html), 0o644)) }
	write(`<h1>Grüße</h1><widget id="day" type="core/date"></widget>`)
	refused("--name", "", "save", page)
	number := regexp.MustCompile(`Added page (\d+): Hall`).FindStringSubmatch(ok("save", page, "--name", "Hall"))
	require.Len(t, number, 2)
	assert.Contains(t, ok("html", number[1]), "Grüße")
	write(`<h1>Later</h1>`)
	assert.Contains(t, ok("save", page, "--page", number[1]), "Hall, on no frame", "keeps its name")
	assert.Contains(t, ok("html", number[1]), "Later")
	assert.Contains(t, ok("list"), number[1]+": Hall (html), on no frame")
	// One of those that come with the server, which isn't HTML
	assert.Contains(t, ok("html", "1"), `type="core/photo"`)
	refused("no page 99", "", "save", page, "--page", "99")
	write(`<script>1</script>`)
	refused("The server says:", "", "save", page, "--name", "Bad")

	a.device(model.Device{Name: "Hall", Width: 800, Height: 480, Orientation: "portrait", DisplayType: "bw"})
	assert.Contains(t, ok("frames"), "Hall: 480x800, bw")
	refused("There are: Hall", "", "preview", page, "--frame", "Attic")
	refused("only for pages", "", "show", "1", "--frame", "Hall")
	refused("token is only for building pages", "", "entities")

	needsChrome(t)
	write(`<style>#flat{height:0} #wide{position:absolute;top:0;left:50vw;width:90vw;height:20vh}</style>
<widget id="flat" type="core/photo"></widget><widget id="wide" type="core/date"></widget>`)
	out = ok("preview", page)
	for _, name := range []string{"hall-800x480-spectra6.jpg", "hall-480x800-spectra6.jpg", "hall-1200x1600-spectra6.jpg", "hall-400x300-bwry.jpg"} {
		f, err := os.Open(filepath.Join(work, "preview", name))
		require.NoError(t, err, out)
		_, err = jpeg.Decode(f)
		f.Close()
		assert.NoError(t, err)
	}
	assert.Contains(t, out, "! flat takes no space")
	assert.Contains(t, out, "! wide goes over the edge")
	assert.Contains(t, ok("preview", page, "--frame", "hall"), "hall-480x800-bw.jpg")
	assert.Contains(t, ok("preview", page, "--frame", "hall", "--inks", "gc4"), "hall-480x800-gc4.jpg")
	assert.Equal(t, 1, strings.Count(ok("preview", page, "--size", "640x384", "--inks", "bw"), ".jpg"))
}

// With a key for that it also puts a page on a frame.
func TestSkillForFrames(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	a := newTestApp(t)
	a.home(map[string]string{"/api/states": `[{"entity_id":"sensor.living","attributes":{"friendly_name":"Living Room Temperature"}},
		{"entity_id":"sensor.attic","attributes":{"friendly_name":"Attic"}}]`})
	d := a.hall(model.Device{Source: model.SourceGallery, DisplayType: "bw"})
	server := httptest.NewServer(a.e)
	defer server.Close()
	key := a.agent("frames")
	run := func(args ...string) (string, error) {
		script, err := filepath.Abs("../skills/photoframe-pages/scripts/pages.py")
		require.NoError(t, err)
		cmd := exec.Command(python, append([]string{script}, args...)...)
		cmd.Env = append(os.Environ(), "PHOTOFRAME_URL="+server.URL, "PHOTOFRAME_TOKEN="+key, "no_proxy=*")
		out, err := cmd.CombinedOutput()
		assert.NotContains(t, string(out), "Traceback")
		return string(out), err
	}
	ok := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		require.NoError(t, err, out)
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		out, err := run(args...)
		require.Error(t, err, out)
		assert.Contains(t, strings.ToLower(out), strings.ToLower(want))
	}
	assert.Contains(t, ok("widgets"), "core/ha-chart")
	frames := ok("frames")
	assert.Contains(t, frames, `schedule aaaaaaaa (0 7 * * *): photos {"source": "gallery"`)
	assert.Contains(t, frames, "schedule bbbbbbbb (0 19 * * *): not from this server")
	assert.Equal(t, "sensor.living: Living Room Temperature\n", ok("entities", "living", "TEMP", "--domain", "sensor,switch"))
	assert.Contains(t, ok("entities", "cellar"), "None of 2 entities")
	assert.Contains(t, ok("choices"), `Gallery: {"source": "gallery"}`)

	page := a.page(map[string]any{"name": "Living", "layout": "html",
		"html": `<widget id="chart" type="core/ha-chart"></widget><placeholder id="more" label="More"></placeholder>`})
	number := fmt.Sprint(page.ID)
	refused("still to choose: entity for chart", "show", number, "--frame", "hall")
	refused("ID.SETTING=VALUE", "show", number, "--frame", "hall", "--set", "entity=sensor.living")
	refused("not JSON", "show", number, "--frame", "hall", "--set", "more.entities=[sensor.living]")
	refused("from this server", "show", number, "--frame", "hall", "--schedule", "bbbbbbbb", "--set", "chart.entity=sensor.living")
	out := ok("show", number, "--frame", "hall", "--set", "chart.entity=sensor.living",
		"--widget", "more=core/ha-values", "--set", `more.entities=["sensor.living", "sensor.attic"]`)
	assert.Contains(t, out, "Hall, schedule aaaaaaaa: page "+number+", Living")
	assert.Contains(t, out, `chart: {"entity": "sensor.living"}`)
	assert.Contains(t, out, `more: core/ha-values {"entities": ["sensor.living", "sensor.attic"]}`)
	assert.Contains(t, ok("frames"), "page "+number+", Living")
	require.NoError(t, a.db.Model(&d).Update("device_config", `{"auto_rotate":false,"rotate_schedules":[]}`).Error)
	refused("0 schedules", "show", number, "--frame", "hall")
	assert.Contains(t, ok("frames"), "doesn't change its picture by itself")
}

// Without Home Assistant an agent isn't told of widgets that can show nothing.
func TestSkillWithoutHomeAssistant(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	a := newTestApp(t)
	server := httptest.NewServer(a.e)
	defer server.Close()
	script, err := filepath.Abs("../skills/photoframe-pages/scripts/pages.py")
	require.NoError(t, err)
	cmd := exec.Command(python, script, "widgets")
	cmd.Env = append(os.Environ(), "PHOTOFRAME_URL="+server.URL, "PHOTOFRAME_TOKEN="+a.agent("pages"), "no_proxy=*")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	assert.Contains(t, string(out), "core/date")
	assert.NotContains(t, string(out), "core/ha-")
	assert.Contains(t, string(out), "isn't connected to it")
}

// Claude Code and Codex find the skill through this list.
func TestSkillsAreListed(t *testing.T) {
	root := filepath.Join(backendRoot(t), "..")
	raw, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	require.NoError(t, err)
	var list struct {
		Name    string
		Plugins []struct{ Name, Source string }
	}
	require.NoError(t, json.Unmarshal(raw, &list))
	guide, err := os.ReadFile(filepath.Join(root, "docs", "AI_AGENTS.md"))
	require.NoError(t, err)
	require.NotEmpty(t, list.Plugins)
	for _, p := range list.Plugins {
		skill, err := os.ReadFile(filepath.Join(root, p.Source, "SKILL.md"))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(skill), "---\nname: "+p.Name+"\ndescription: "))
		assert.Contains(t, string(guide), p.Name+"@"+list.Name)
		for _, link := range regexp.MustCompile(`\]\(([\w/.-]+)\)`).FindAllStringSubmatch(string(skill), -1) {
			assert.FileExists(t, filepath.Join(root, p.Source, link[1]))
		}
	}
}
