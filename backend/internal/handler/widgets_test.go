package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

// fakeHub is GitHub with one widget, ann/clock in the repo Ann/clock.
type fakeHub struct {
	*httptest.Server
	commit, version string
	asked           []string
}

func newFakeHub(t *testing.T) *fakeHub {
	hub := &fakeHub{commit: strings.Repeat("a", 40), version: "1.0.0"}
	hub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.asked = append(hub.asked, r.URL.Path)
		if r.URL.Path == "/repos/Ann/clock/commits" {
			_, _ = w.Write([]byte(`[{"sha": "` + hub.commit + `"}]`))
			return
		}
		name, ok := strings.CutPrefix(r.URL.Path, "/Ann/clock/"+hub.commit+"/")
		if text := clockFiles("ann/clock", hub.version)[name]; ok && text != "" {
			_, _ = w.Write([]byte(text))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(hub.Close)
	return hub
}

func clockFiles(id, version string) map[string]string {
	return map[string]string{
		"widget.yaml": "api: 1\nid: " + id + "\nname: Clock\nversion: " + version + "\nsizes: [card]\n" +
			"settings:\n  entity: {type: ha_entity, label: Entity, required: true}\n" +
			"data:\n  now: {from: home_assistant.state, entity: $entity}\n",
		"widget.html": "<p>Hello</p>",
		"sample.json": `{"settings": {"entity": "sensor.a"}, "data": {"now": {"state": "1"}}}`,
	}
}

func clockZip(t *testing.T, id, version string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, text := range clockFiles(id, version) {
		f, err := z.Create("clock/" + name)
		require.NoError(t, err)
		_, err = f.Write([]byte(text))
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	return out.Bytes()
}

type looked struct {
	Widget    struct{ ID, Version string }
	Reads     []string
	Origin    widget.Origin
	Installed *listedWidget
	Broken    bool
	Pictures  []struct {
		Size     string
		Image    []byte
		Problems []string
	}
}

type listedWidget struct {
	ID, Version string
	Origin      widget.Origin
	Reads       []string
	Pages       []string
}

func (a *testApp) addedWidgets() (out struct {
	Widgets []listedWidget
	Broken  []struct{ ID, Error string }
}) {
	rec := a.admin(http.MethodGet, "/api/widgets/installed", nil)
	require.Equal(a.t, http.StatusOK, rec.Code)
	assert.NotContains(a.t, rec.Body.String(), "null")
	require.NoError(a.t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func TestInstallFromAZip(t *testing.T) {
	a := newTestApp(t)
	send := func(where, version string, fields map[string]string) *httptest.ResponseRecorder {
		return a.admin(http.MethodPost, "/api/widgets/"+where, upload(t, "clock.zip", clockZip(t, "local/clock", version), fields))
	}
	assert.Empty(t, a.addedWidgets().Widgets)

	rec := send("look", "1.0.0", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	seen := decodeJSON[looked](t, rec)
	assert.Equal(t, "local/clock", seen.Widget.ID)
	assert.Equal(t, []string{"Values of Home Assistant that you pick"}, seen.Reads)
	assert.Nil(t, seen.Installed)
	assert.Empty(t, seen.Pictures, "its code ran nowhere")
	assert.Empty(t, a.addedWidgets().Widgets, "only looked at")

	require.Equal(t, http.StatusOK, send("install", "1.0.0", nil).Code)
	list := a.addedWidgets()
	require.Len(t, list.Widgets, 1)
	assert.Equal(t, widget.FromZip, list.Widgets[0].Origin.From)
	assert.Equal(t, []string{}, list.Widgets[0].Pages)
	assert.Contains(t, a.admin(http.MethodGet, "/api/widgets", nil).Body.String(), `"from":"zip"`, "pages offer it, with a mark")

	assert.Equal(t, http.StatusConflict, send("install", "1.1.0", nil).Code)
	assert.Equal(t, "1.0.0", decodeJSON[looked](t, send("look", "1.1.0", nil)).Installed.Version)
	require.Equal(t, http.StatusOK, send("install", "1.1.0", map[string]string{"replace": "true"}).Code)
	assert.Equal(t, "1.1.0", a.addedWidgets().Widgets[0].Version)

	rec = a.admin(http.MethodGet, "/api/widgets/local/clock/zip", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Disposition"), `"clock.zip"`)
	files, err := widget.FilesInZip(rec.Body.Bytes())
	require.NoError(t, err)
	assert.Equal(t, clockFiles("local/clock", "1.1.0")["widget.yaml"], string(files["widget.yaml"]))
	assert.NotContains(t, files, ".origin.json")
}

func TestInstallRefuses(t *testing.T) {
	a := newTestApp(t)
	file := func(data []byte) func() any {
		return func() any { return upload(t, "x.zip", data, nil) }
	}
	link := func(url, commit string) func() any {
		return func() any { return map[string]any{"url": url, "commit": commit} }
	}
	for why, body := range map[string]func() any{
		"Widgets called core/":           file(clockZip(t, "core/clock", "1.0.0")),
		"This is not a zip file":         file([]byte("hello")),
		"Send a zip":                     file(nil),
		`widget.yaml: `:                  file(clockZip(t, "Clock", "1.0.0")),
		"The zip is larger than 2 MB":    file(make([]byte, widget.MaxZip+1)),
		"Paste the address of a repo":    link("https://example.com/a/b", ""),
		"GitHub has no such public repo": link("https://github.com/Ann/other", ""),
		"That is not a commit":           link("https://github.com/Ann/clock", "main"),
	} {
		for _, where := range []string{"look", "install"} {
			rec := a.admin(http.MethodPost, "/api/widgets/"+where, body())
			assert.Equal(t, http.StatusBadRequest, rec.Code, why)
			assert.Contains(t, rec.Body.String(), why, where)
		}
	}
	assert.Empty(t, a.addedWidgets().Widgets)
}

func TestInstallFromGitHub(t *testing.T) {
	a := newTestApp(t)
	link := map[string]any{"url": "https://github.com/Ann/clock"}
	rec := a.admin(http.MethodPost, "/api/widgets/look", link)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	seen := decodeJSON[looked](t, rec)
	assert.Equal(t, a.hub.commit, seen.Origin.Commit)

	// The one that was looked at
	link["commit"] = seen.Origin.Commit
	a.hub.asked = nil
	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, "/api/widgets/install", link).Code)
	assert.NotContains(t, a.hub.asked, "/repos/Ann/clock/commits")
	assert.Equal(t, "Ann/clock", a.addedWidgets().Widgets[0].Origin.Repo)

	newer := func() string {
		rec := a.admin(http.MethodGet, "/api/widgets/ann/clock/update", nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return strings.TrimSpace(rec.Body.String())
	}
	assert.Contains(t, newer(), `"newer":false`)
	a.hub.commit, a.hub.version = strings.Repeat("b", 40), "2.0.0"
	assert.Contains(t, newer(), `"newer":true`)
	assert.Equal(t, "1.0.0", a.addedWidgets().Widgets[0].Version, "only told")
	link["commit"], link["replace"] = a.hub.commit, true
	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, "/api/widgets/install", link).Code)
	assert.Equal(t, "2.0.0", a.addedWidgets().Widgets[0].Version)

	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, "/api/widgets/ann/other/update", nil).Code)
}

func TestCopyAndRemoveWidgets(t *testing.T) {
	a := newTestApp(t)
	copyOf := func(id, name string) int {
		return a.admin(http.MethodPost, "/api/widgets/"+id+"/copy", map[string]any{"id": name, "name": "Our day"}).Code
	}
	require.Equal(t, http.StatusOK, copyOf("core/date", "day"))
	assert.Equal(t, http.StatusConflict, copyOf("core/date", "day"))
	assert.Equal(t, http.StatusBadRequest, copyOf("core/date", "../day"))
	assert.Equal(t, http.StatusBadRequest, copyOf("core/photo", "mine"))
	assert.Equal(t, http.StatusNotFound, copyOf("ann/none", "mine"))
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, "/api/widgets/local/day/update", nil).Code)

	// On a page it stays, also where a frame has it in place of another
	card := map[string]any{"zone": "cards", "widget": "local/day"}
	page := a.page(dashboard(card))
	assert.Equal(t, []string{"Morning"}, a.addedWidgets().Widgets[0].Pages)
	remove := func(id string) *httptest.ResponseRecorder {
		return a.admin(http.MethodDelete, "/api/widgets/"+id, nil)
	}
	rec := remove("local/day")
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "It is on Morning")
	require.Equal(t, http.StatusOK, a.admin(http.MethodDelete, pagesPath+"/"+fmt.Sprint(page.ID), nil).Code)

	other := a.page(map[string]any{"name": "Evening", "layout": "dashboard", "items": []any{map[string]any{"zone": "cards", "widget": "core/date"}}})
	frame := model.Device{Name: "Kitchen"}
	require.NoError(t, a.db.Create(&frame).Error)
	require.NoError(t, a.db.Create(&model.PageSetup{DeviceID: frame.ID, PageID: other.ID,
		Spots: map[string]model.Spot{other.Items[0].ID: {Widget: "local/day"}}}).Error)
	assert.Contains(t, remove("local/day").Body.String(), "It is on Evening")
	require.Equal(t, http.StatusOK, a.admin(http.MethodDelete, pagesPath+"/"+fmt.Sprint(other.ID), nil).Code)

	require.Equal(t, http.StatusOK, remove("local/day").Code)
	assert.Empty(t, a.addedWidgets().Widgets)
	assert.Equal(t, http.StatusNotFound, remove("local/day").Code)
	assert.Equal(t, http.StatusNotFound, remove("core/date").Code)
}

// A folder somebody works on is read each time, and told about if it is wrong.
func TestWidgetInItsFolder(t *testing.T) {
	a := newTestApp(t)
	at := filepath.Join(a.dataDir, "widgets", "local", "clock")
	require.NoError(t, os.MkdirAll(at, 0o755))
	for name, text := range clockFiles("local/clock", "1.0.0") {
		require.NoError(t, os.WriteFile(filepath.Join(at, name), []byte(text), 0o644))
	}
	list := a.addedWidgets()
	require.Len(t, list.Widgets, 1)
	assert.Equal(t, widget.FromFolder, list.Widgets[0].Origin.From)
	require.NoError(t, os.Remove(filepath.Join(at, "sample.json")))
	list = a.addedWidgets()
	assert.Empty(t, list.Widgets)
	require.Len(t, list.Broken, 1)
	assert.Equal(t, "local/clock", list.Broken[0].ID)
	assert.Contains(t, list.Broken[0].Error, "sample.json")
	rec := a.admin(http.MethodPost, "/api/widgets/look", upload(t, "x.zip", clockZip(t, "local/clock", "1.1.0"), nil))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, decodeJSON[looked](t, rec).Broken, "there is one to replace")
	require.Equal(t, http.StatusOK, a.admin(http.MethodDelete, "/api/widgets/local/clock", nil).Code)
}

func TestPicturesOfAWidget(t *testing.T) {
	a := newTestApp(t)
	needsChrome(t)
	rec := a.admin(http.MethodPost, "/api/widgets/look", upload(t, "x.zip", clockZip(t, "local/clock", "1.0.0"), map[string]string{"draw": "true"}))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	pictures := decodeJSON[looked](t, rec).Pictures
	require.Len(t, pictures, 1)
	assert.Equal(t, "card", pictures[0].Size)
	assert.Empty(t, pictures[0].Problems)
	assert.Equal(t, []byte{0xff, 0xd8}, pictures[0].Image[:2], "a JPEG")
	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, "/api/widgets/core/date/pictures", nil).Code)
	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, "/api/widgets/core/photo/pictures", nil).Code)
	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodGet, "/api/widgets/ann/none/pictures", nil).Code)
}

// The key of an agent that makes widgets is for the owner's own ones only.
func TestKeyForWidgets(t *testing.T) {
	a := newTestApp(t)
	key := a.agent("widgets")
	ask := func(method, path string, body any) *httptest.ResponseRecorder {
		return a.request(method, path, body, key)
	}
	install := func(id, version string, fields map[string]string) *httptest.ResponseRecorder {
		return ask(http.MethodPost, "/api/widgets/install", upload(t, "x.zip", clockZip(t, id, version), fields))
	}
	require.Equal(t, http.StatusOK, a.admin(http.MethodPost, "/api/widgets/install", upload(t, "x.zip", clockZip(t, "ann/clock", "1.0.0"), nil)).Code)

	require.Equal(t, http.StatusOK, install("local/clock", "1.0.0", nil).Code)
	assert.Equal(t, http.StatusConflict, install("local/clock", "1.1.0", nil).Code)
	require.Equal(t, http.StatusOK, install("local/clock", "1.1.0", map[string]string{"replace": "true"}).Code)
	assert.Equal(t, http.StatusForbidden, install("ann/clock", "1.1.0", map[string]string{"replace": "true"}).Code)
	assert.Equal(t, http.StatusForbidden, install("bob/clock", "1.0.0", nil).Code)
	all := a.addedWidgets().Widgets
	require.Len(t, all, 2)
	for _, one := range all {
		assert.Equal(t, map[string]string{"ann/clock": "zip", "local/clock": "agent"}[one.ID], one.Origin.From)
	}

	rec := ask(http.MethodGet, "/api/widgets/installed", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "local/clock")
	assert.NotContains(t, rec.Body.String(), "ann/clock")
	assert.Equal(t, http.StatusOK, ask(http.MethodGet, "/api/widgets/core/date/zip", nil).Code)
	assert.Equal(t, http.StatusOK, ask(http.MethodGet, "/api/widgets/local/clock/zip", nil).Code)
	assert.Equal(t, http.StatusForbidden, ask(http.MethodGet, "/api/widgets/ann/clock/zip", nil).Code)

	// It doesn't make the server ask GitHub
	for _, path := range []string{"install", "try"} {
		assert.Equal(t, http.StatusBadRequest, ask(http.MethodPost, "/api/widgets/"+path, map[string]any{"url": "github.com/Ann/clock"}).Code)
	}
	for path, method := range map[string]string{
		"/api/widgets/look": http.MethodPost, "/api/widgets/local/clock": http.MethodDelete, "/api/widgets/core/date/copy": http.MethodPost,
		"/api/widgets/core/date/pictures": http.MethodGet, "/api/pages": http.MethodGet, "/api/widgets": http.MethodGet,
		"/api/layout-preview": http.MethodPost, "/api/devices": http.MethodGet, "/api/settings": http.MethodGet,
		"/api/home-assistant/entities": http.MethodGet, "/api/auth/tokens": http.MethodGet,
	} {
		rec := ask(method, path, nil)
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
		assert.Contains(t, rec.Body.String(), "only for making widgets", path)
	}
	// Nor do other agents reach widgets
	for _, scope := range []string{"pages", "frames"} {
		other := a.agent(scope)
		for _, path := range []string{"install", "try"} {
			assert.Equal(t, http.StatusForbidden, a.request(http.MethodPost, "/api/widgets/"+path, upload(t, "x.zip", clockZip(t, "local/other", "1.0.0"), nil), other).Code)
		}
	}
}

type tried struct {
	Problems []struct{ Where, Message string }
	Pictures []struct {
		Name  string
		Image []byte
	}
}

func TestTryAWidget(t *testing.T) {
	a := newTestApp(t)
	key := a.agent("widgets")
	try := func(raw []byte, pictures string) tried {
		rec := a.request(http.MethodPost, "/api/widgets/try", upload(t, "x.zip", raw, map[string]string{"pictures": pictures}), key)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "null")
		return decodeJSON[tried](t, rec)
	}
	// Mistakes are an answer
	got := try(clockZip(t, "local/clock", "one"), "")
	require.Len(t, got.Problems, 1)
	assert.Equal(t, "files", got.Problems[0].Where)
	assert.Contains(t, got.Problems[0].Message, "version")
	rec := a.request(http.MethodPost, "/api/widgets/try", upload(t, "x.zip", clockZip(t, "local/clock", "1.0.0"), map[string]string{"pictures": "few"}), key)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// One that calls itself ours isn't drawn, as ours have fewer limits
	got = try(clockZip(t, "core/clock", "1.0.0"), "some")
	require.Len(t, got.Problems, 1)
	assert.Contains(t, got.Problems[0].Message, "come with the server")
	assert.Empty(t, got.Pictures)

	needsChrome(t)
	assert.Empty(t, try(clockZip(t, "local/clock", "1.0.0"), "").Pictures)
	assert.Empty(t, a.addedWidgets().Widgets, "it is not added")
	if _, err := exec.LookPath("epaper-image-convert"); err != nil {
		t.Skip("epaper-image-convert is not on PATH")
	}
	pictures := try(clockZip(t, "local/clock", "1.0.0"), "some").Pictures
	require.Len(t, pictures, 3)
	assert.Equal(t, "card_six-colors-7in_landscape.png", pictures[0].Name)
	img, err := png.Decode(bytes.NewReader(pictures[1].Image))
	require.NoError(t, err)
	assert.Equal(t, image.Pt(480, 800), img.Bounds().Size())
}
