package widget

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func someFiles(id, version string) Files {
	return Files{
		"widget.yaml": []byte("api: 1\nid: " + id + "\nname: Clock\nversion: " + version + "\nsizes: [card]\ndata:\n  today: {from: time}\n"),
		"widget.html": []byte("<p>Hello</p>"),
		"sample.json": []byte(`{"data": {"today": {}}}`),
		"LICENSE":     []byte("MIT"),
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, text := range files {
		f, err := z.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(text))
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	return out.Bytes()
}

func TestLibrary(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "widgets")
	l := OpenLibrary(folder)
	Use(l)
	t.Cleanup(func() { Use(nil) })
	assert.Empty(t, l.All())
	assert.Nil(t, Find("ann/clock"))

	origin := Origin{From: FromGitHub, Repo: "ann/clock", Commit: "abc"}
	one, err := l.Install(someFiles("ann/clock", "1.0.0"), origin, false)
	require.NoError(t, err)
	assert.Equal(t, origin, one.Origin)
	assert.Equal(t, one.Widget, Find("ann/clock"), "pages have it")
	assert.Contains(t, All(), one.Widget)
	assert.Equal(t, Photo, All()[0].ID, "ours first")

	_, err = l.Install(someFiles("ann/clock", "1.1.0"), origin, false)
	assert.ErrorIs(t, err, ErrInstalled)
	assert.Equal(t, "1.0.0", Find("ann/clock").Version)
	_, err = l.Install(someFiles("ann/clock", "1.1.0"), origin, true)
	require.NoError(t, err)
	assert.Equal(t, "1.1.0", Find("ann/clock").Version)

	// As after a restart
	again := OpenLibrary(folder).Find("ann/clock")
	require.NotNil(t, again)
	assert.Equal(t, origin, again.Origin)
	left, err := os.ReadDir(folder)
	require.NoError(t, err)
	assert.Len(t, left, 1, "nothing of the installing stays")

	files, err := l.FilesOf("ann/clock")
	require.NoError(t, err)
	assert.Equal(t, someFiles("ann/clock", "1.1.0"), files)

	require.NoError(t, l.Remove("ann/clock"))
	assert.Nil(t, Find("ann/clock"))
	assert.ErrorIs(t, l.Remove("ann/clock"), ErrNoWidget)
	assert.NoDirExists(t, filepath.Join(folder, "ann"))
}

// A power cut while one is replaced leaves the old or the new one, no more.
func TestPowerCutWhileReplacing(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "widgets")
	_, err := OpenLibrary(folder).Install(someFiles("ann/clock", "1.0.0"), Origin{From: FromZip}, false)
	require.NoError(t, err)
	at, old, fresh := filepath.Join(folder, "ann", "clock"), filepath.Join(folder, "ann", ".old-clock"), filepath.Join(folder, ".new-1")
	after := func() []*Installed {
		all := OpenLibrary(folder).All()
		assert.NoDirExists(t, old)
		assert.NoDirExists(t, fresh)
		return all
	}

	// Between taking the old one away and putting the new one there
	require.NoError(t, os.Mkdir(fresh, 0o755))
	require.NoError(t, os.Rename(at, old))
	// It is kept if it can't be put back at once
	require.NoError(t, os.Chmod(filepath.Dir(at), 0o555))
	assert.Empty(t, OpenLibrary(folder).All())
	require.NoError(t, os.Chmod(filepath.Dir(at), 0o755))
	assert.FileExists(t, filepath.Join(old, "widget.yaml"))
	all := after()
	require.Len(t, all, 1)
	assert.Equal(t, "1.0.0", all[0].Version)

	// With the new one there already
	require.NoError(t, os.Mkdir(old, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(old, "widget.yaml"), nil, 0o644))
	require.Len(t, after(), 1)
}

// Widgets called core/ are trusted more, so nobody can add one.
func TestNobodyAddsAWidgetOfOurs(t *testing.T) {
	folder := t.TempDir()
	l := OpenLibrary(folder)
	for _, id := range []string{Date, "core/new"} {
		_, err := l.Install(someFiles(id, "1.0.0"), Origin{}, true)
		assert.ErrorIs(t, err, ErrReserved, id)
	}
	// Nor by hand
	at := filepath.Join(folder, "core", "new")
	require.NoError(t, os.MkdirAll(at, 0o755))
	for name, raw := range someFiles("core/new", "1.0.0") {
		require.NoError(t, os.WriteFile(filepath.Join(at, name), raw, 0o600))
	}
	l.Reload()
	assert.Nil(t, l.Find("core/new"))
	assert.Contains(t, l.Broken()["core/new"], "come with the server")
}

func TestAFolderPutThereByHand(t *testing.T) {
	folder := t.TempDir()
	put := func(id string, files Files) {
		at := filepath.Join(folder, filepath.FromSlash(id))
		require.NoError(t, os.MkdirAll(at, 0o755))
		for name, raw := range files {
			require.NoError(t, os.WriteFile(filepath.Join(at, name), raw, 0o600))
		}
	}
	put("local/clock", someFiles("local/clock", "1.0.0"))
	put("local/other", someFiles("local/clock", "1.0.0"))
	bare := someFiles("local/bare", "1.0.0")
	delete(bare, "widget.html")
	put("local/bare", bare)
	put(".new-123/x", someFiles("local/x", "1.0.0"))
	l := OpenLibrary(folder)
	require.Len(t, l.All(), 1)
	assert.Equal(t, Origin{From: FromFolder}, l.Find("local/clock").Origin)
	assert.Equal(t, map[string]string{
		"local/other": "widget.yaml: its id is local/clock, but the folder is local/other",
		"local/bare":  "widget.html: missing or not readable",
	}, l.Broken())
	require.NoError(t, l.Remove("local/bare"), "a broken one can be taken away")
	assert.Len(t, l.Broken(), 1)
	for _, id := range []string{"../x", "local", "", "local/../local/clock"} {
		assert.ErrorIs(t, l.Remove(id), ErrNoWidget, "%q", id)
	}
	assert.NotNil(t, l.Find("local/clock"))
}

func TestFilesInZip(t *testing.T) {
	packed, err := someFiles("local/clock", "1.0.0").Zip("clock")
	require.NoError(t, err)
	files, err := FilesInZip(packed)
	require.NoError(t, err)
	assert.Equal(t, someFiles("local/clock", "1.0.0"), files)

	const yaml = "api: 1"
	files, err = FilesInZip(zipOf(t, map[string]string{
		"a/b/widget.yaml": yaml, "a/b/widget.html": "x", "a/b/evil.sh": "x", "../../etc/passwd": "x",
		"__MACOSX/a/b/widget.yaml": "x",
	}))
	require.NoError(t, err)
	assert.Equal(t, Files{"widget.yaml": []byte(yaml), "widget.html": []byte("x")}, files, "only what a widget has")

	for why, raw := range map[string][]byte{
		"not a zip":    []byte("hello"),
		"is missing":   zipOf(t, map[string]string{"readme.txt": "x"}),
		"several":      zipOf(t, map[string]string{"a/widget.yaml": yaml, "b/widget.yaml": yaml}),
		"larger than":  make([]byte, MaxZip+1),
		"can't be use": zipOf(t, map[string]string{"../widget.yaml": yaml}),
	} {
		_, err := FilesInZip(raw)
		assert.ErrorContains(t, err, why)
	}

	// One that is small only as long as it is packed
	bomb := zipOf(t, map[string]string{"widget.yaml": strings.Repeat("a", 50<<20)})
	require.Less(t, len(bomb), MaxZip)
	files, err = FilesInZip(bomb)
	require.NoError(t, err)
	assert.Len(t, files["widget.yaml"], MaxFile+1)
	_, err = Load(files)
	assert.ErrorContains(t, err, "larger than")
}

func TestCopyOfAWidget(t *testing.T) {
	l := OpenLibrary(t.TempDir())
	copied := func(id, name string) (*Installed, error) {
		files, origin, err := l.Copied(id, name, "")
		if err != nil {
			return nil, err
		}
		return l.Install(files, origin, false)
	}
	one, err := copied(Weather, "my-weather")
	require.NoError(t, err)
	assert.Equal(t, "local/my-weather", one.ID)
	assert.Equal(t, FromCopy, one.Origin.From)
	assert.Equal(t, Weather, one.Origin.Of)
	assert.Equal(t, core()[Weather].HTML, one.HTML)
	assert.Equal(t, core()[Weather].Name, one.Name)
	for _, name := range []string{"Our: \"weather\" # 1", "天氣"} {
		files, _, err := l.Copied(Weather, "named", " "+name+" ")
		require.NoError(t, err)
		w, err := Check(files)
		require.NoError(t, err)
		assert.Equal(t, name, w.Name)
		assert.Equal(t, "local/named", w.ID)
	}
	_, err = copied(Weather, "my-weather")
	assert.ErrorIs(t, err, ErrInstalled)
	_, err = copied("local/my-weather", "another")
	assert.NoError(t, err)
	for _, id := range coreIDs {
		if id != Photo {
			_, err = copied(id, "of-"+strings.TrimPrefix(id, "core/"))
			assert.NoError(t, err, id)
		}
	}
	_, err = copied(Photo, "x")
	assert.ErrorContains(t, err, "only core/photo")
	_, err = copied(Weather, "../x")
	assert.ErrorContains(t, err, "small letters")
	_, err = copied("ann/none", "x")
	assert.ErrorIs(t, err, ErrNoWidget)
}

// Only the server's own files are trusted, not a name.
func TestANameIsNotTrusted(t *testing.T) {
	assert.True(t, Find(Date).ours())
	w, err := Load(someFiles(Date, "1.0.0"))
	require.NoError(t, err)
	assert.False(t, w.ours())
}
