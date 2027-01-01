package handler

import (
	"encoding/json"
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
	out, err := run(strings.TrimPrefix(server.URL, "http://")+"/\n"+key+"\n", "login")
	require.NoError(t, err, out)
	assert.NotContains(t, out, key)
	info, err := os.Stat(kept)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	assert.Contains(t, ok("widgets"), "core/ha-chart")
	assert.Contains(t, ok("widgets"), "entity: chosen on each frame")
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
	assert.Equal(t, 1, strings.Count(ok("preview", page, "--size", "640x384", "--inks", "bw"), ".jpg"))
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
