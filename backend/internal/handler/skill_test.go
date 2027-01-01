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
	key := a.agent()
	refused("doesn't accept the token", server.URL+"\nwrong\n", "login")
	refused("Can't reach", "http://127.0.0.1:1\n"+key+"\n", "login")
	elsewhere := httptest.NewServer(http.RedirectHandler(server.URL+"/api/pages", http.StatusFound))
	defer elsewhere.Close()
	refused("sent us on", elsewhere.URL+"\n"+key+"\n", "login")
	kept := filepath.Join(config, "photoframe-agent.json")
	assert.NoFileExists(t, kept)
	refused("http:// or https://", strings.TrimPrefix(server.URL, "http://")+"\n"+key+"\n", "login")
	out, err := run(key+"\n", "login", server.URL+"/")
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

	look := filepath.Join(work, "look.html")
	require.NoError(t, os.WriteFile(look, []byte(`<setting id="look" type="choice" label="Look" options="Light, Dark"></setting><style>[data-look="Dark"] body { background: #000000; }</style>`), 0o600))
	picture := func(args ...string) string {
		out := ok(append([]string{"preview", look, "--size", "400x300"}, args...)...)
		raw, err := os.ReadFile(strings.TrimSpace(out))
		require.NoError(t, err)
		return string(raw)
	}
	assert.NotEqual(t, picture(), picture("--set", "look=Dark"))
	refused("no <setting> with the id font", "", "preview", look, "--set", "font=Dark")
	refused("no <setting> with the id hall", "", "preview", page, "--set", "hall=Dark")
}

// It also puts a page on a frame.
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
	key := a.agent()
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
		"html": `<setting id="look" type="choice" label="Look" options="Light, Dark"></setting><setting id="large" type="switch" label="Large"></setting>
			<widget id="chart" type="core/ha-chart"></widget><placeholder id="more" label="More"></placeholder>`})
	assert.Contains(t, ok("list"), "look: Look (one of Light, Dark; Light unless")
	assert.Contains(t, ok("list"), "large: Large (one of true, false; false unless")
	number := fmt.Sprint(page.ID)
	refused("still to choose: entity for chart", "show", number, "--frame", "hall")
	refused("no setting", "show", number, "--frame", "hall", "--set", "entity=sensor.living")
	refused("ID.SETTING=VALUE", "show", number, "--frame", "hall", "--set", "chart.entity")
	refused("none of Light, Dark", "show", number, "--frame", "hall", "--set", "look=Gray", "--set", "chart.entity=sensor.living")
	refused("not JSON", "show", number, "--frame", "hall", "--set", "more.entities=[sensor.living]")
	refused("from this server", "show", number, "--frame", "hall", "--schedule", "bbbbbbbb", "--set", "chart.entity=sensor.living")
	out := ok("show", number, "--frame", "hall", "--set", "chart.entity=sensor.living", "--set", "look=Dark", "--set", "large=true",
		"--widget", "more=core/ha-values", "--set", `more.entities=["sensor.living", "sensor.attic"]`)
	assert.Contains(t, out, "Hall, schedule aaaaaaaa: page "+number+", Living")
	assert.Contains(t, out, `chart: {"entity": "sensor.living"}`)
	assert.Contains(t, out, `the page itself: {"large": true, "look": "Dark"}`)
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
	cmd.Env = append(os.Environ(), "PHOTOFRAME_URL="+server.URL, "PHOTOFRAME_TOKEN="+a.agent(), "no_proxy=*")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	assert.Contains(t, string(out), "core/date")
	assert.NotContains(t, string(out), "core/ha-")
	assert.Contains(t, string(out), "isn't connected to it")
}

// Claude Code and Codex find the skills through this list.
func TestSkillsAreListed(t *testing.T) {
	root := filepath.Join(backendRoot(t), "..")
	raw, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	require.NoError(t, err)
	var list struct {
		Name    string
		Plugins []struct {
			Name, Source string
			Skills       []string
		}
	}
	require.NoError(t, json.Unmarshal(raw, &list))
	guide, err := os.ReadFile(filepath.Join(root, "docs", "AI_AGENTS.md"))
	require.NoError(t, err)
	listed := []string{}
	for _, p := range list.Plugins {
		assert.Contains(t, string(guide), p.Name+"@"+list.Name)
		for _, name := range p.Skills {
			folder := filepath.Join(root, p.Source, name)
			listed = append(listed, folder)
			skill, err := os.ReadFile(filepath.Join(folder, "SKILL.md"))
			require.NoError(t, err)
			assert.True(t, strings.HasPrefix(string(skill), "---\nname: "+filepath.Base(folder)+"\ndescription: "))
			for _, link := range regexp.MustCompile(`\]\(([\w/.-]+)\)`).FindAllStringSubmatch(string(skill), -1) {
				_, err := os.Stat(filepath.Join(folder, link[1]))
				assert.NoError(t, err)
			}
		}
	}
	all, err := filepath.Glob(filepath.Join(root, "skills", "*"))
	require.NoError(t, err)
	assert.ElementsMatch(t, all, listed)
}

// The same for the one that makes widgets.
func TestSkillForWidgets(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	a := newTestApp(t)
	script, err := filepath.Abs("../skills/photoframe-widgets/scripts/widgets.py")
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
	refused := func(want string, args ...string) {
		t.Helper()
		out, err := run("", args...)
		require.Error(t, err, out)
		assert.Contains(t, out, want)
		assert.NotContains(t, out, "Traceback")
	}

	refused("login", "list")
	_, frame := a.device(model.Device{Name: "Hall"})
	framesOnly, err := run(server.URL+"\n"+frame+"\n", "login")
	require.Error(t, err)
	assert.Contains(t, framesOnly, "can only fetch images")
	key := a.agent()
	out, err := run(key+"\n", "login", server.URL+"/")
	require.NoError(t, err, out)
	assert.NotContains(t, out, key)
	info, err := os.Stat(filepath.Join(config, "photoframe-agent.json"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	// That login is for the other skill, too
	pages := exec.Command(python, filepath.Join(filepath.Dir(script), "../../photoframe-pages/scripts/pages.py"), "list")
	pages.Env = append(os.Environ(), "XDG_CONFIG_HOME="+config, "PHOTOFRAME_URL=", "PHOTOFRAME_TOKEN=", "no_proxy=*")
	listed, err := pages.CombinedOutput()
	require.NoError(t, err, string(listed))

	assert.Contains(t, ok("list"), "None")
	ok("get", "core/ha-chart", "chart")
	assert.FileExists(t, filepath.Join(work, "chart", "widget.html"))
	refused("is there already", "get", "core/date", "chart")
	refused("The server says:", "get", "core/none")
	refused("Name it as", "get", "../date")
	refused("is there already", "get", "core/date", filepath.Join("chart", "widget.yaml"))
	refused("no widget.yaml", "check", work)
	refused("The server says:", "install", "chart") // Still called core/

	manifest := filepath.Join(work, "chart", "widget.yaml")
	write := func(old, now string) {
		raw, err := os.ReadFile(manifest)
		require.NoError(t, err)
		require.Contains(t, string(raw), old)
		require.NoError(t, os.WriteFile(manifest, []byte(strings.Replace(string(raw), old, now, 1)), 0o644))
	}
	write("core/ha-chart", "local/chart")
	write("version: 1.0.0", "version: one")
	refused("! files: widget.yaml: version", "check", "chart")
	write("version: one", "version: 1.0.1")
	require.NoError(t, os.WriteFile(filepath.Join(work, "other.json"), []byte(`{"now": "noon", "data": {"series": {}}}`), 0o644))
	refused("sample.json: now is a time", "check", "chart", "--sample", "other.json")
	refused("There is no none.json", "check", "chart", "--sample", "none.json")
	assert.Contains(t, ok("install", "chart"), "Installed Chart 1.0.1 (local/chart)")
	refused("The server says:", "install", "chart")
	ok("install", "chart", "--replace")
	assert.Contains(t, ok("list"), "local/chart 1.0.1: Chart, on no page")

	needsChrome(t)
	assert.Contains(t, ok("check", "chart"), "Nothing wrong")
	if _, err := exec.LookPath("epaper-image-convert"); err != nil {
		t.Skip("epaper-image-convert is not on PATH")
	}
	pictures := regexp.MustCompile(`(?m)^.*\.png$`).FindAllString(ok("preview", "chart"), -1)
	require.Len(t, pictures, 6) // A card and a panel
	for _, one := range pictures {
		assert.FileExists(t, filepath.Join(work, one))
	}
}
