package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/widget"
)

func TestParseGitHubLink(t *testing.T) {
	for link, want := range map[string]GitHubPlace{
		"https://github.com/Ann/widgets":                              {Owner: "Ann", Repo: "widgets"},
		" github.com/ann/widgets/ ":                                   {Owner: "ann", Repo: "widgets"},
		"https://github.com/ann/widgets.git":                          {Owner: "ann", Repo: "widgets"},
		"https://github.com/ann/widgets/tree/main":                    {Owner: "ann", Repo: "widgets", Ref: "main"},
		"https://github.com/ann/widgets/tree/v1/a/my%20clock?tab=x#y": {Owner: "ann", Repo: "widgets", Ref: "v1", Folder: "a/my clock"},
		"https://github.com/ann/widgets/blob/main/clock/widget.yaml":  {Owner: "ann", Repo: "widgets", Ref: "main", Folder: "clock"},
		"https://github.com/ann/widgets/blob/main/widget.yaml":        {Owner: "ann", Repo: "widgets", Ref: "main"},
	} {
		got, err := ParseGitHubLink(link)
		assert.NoError(t, err, link)
		assert.Equal(t, want, got, link)
	}
	for _, link := range []string{
		"", "hello", "https://github.com", "https://github.com/ann", "https://gitlab.com/ann/widgets",
		"https://github.com.evil.com/ann/widgets", "https://github.com@evil.com/ann/widgets", "ftp://github.com/ann/widgets",
		"https://github.com/ann/..", "https://github.com/ann/widgets/tree/main/../../x", "https://github.com/ann/widgets/issues/1",
		"https://github.com/ann/widgets/tree/main/%2e%2e/x", "https://github.com/ann/widgets/blob/main/clock/widget.html",
		"https://github.com/a%2Fb/c", "https://github.com:8080/ann/widgets",
	} {
		_, err := ParseGitHubLink(link)
		assert.Error(t, err, link)
	}
}

func TestGitHubWidgets(t *testing.T) {
	commit := strings.Repeat("ab", 20)
	id := "ann/clock"
	status := http.StatusOK
	var asked []string
	var hub *httptest.Server
	hub = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String())
		switch {
		case status != http.StatusOK:
			w.WriteHeader(status)
		case strings.HasPrefix(r.URL.Path, "/repos/Ann/old"):
			http.Redirect(w, r, hub.URL+"/repos/Ann/widgets/commits", http.StatusMovedPermanently)
		case strings.HasPrefix(r.URL.Path, "/repos/Ann/away"):
			http.Redirect(w, r, "http://127.0.0.1:1/", http.StatusFound)
		case r.URL.Path == "/repos/Ann/widgets/commits":
			if r.URL.Query().Get("path") == "none" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[{"sha": "` + commit + `"}]`))
		case r.URL.Path == "/Ann/widgets/"+commit+"/my clock/widget.yaml":
			_, _ = w.Write([]byte("api: 1\nid: " + id + "\nname: Clock\nversion: 1.0.0\nsizes: [card]\n"))
		case strings.HasSuffix(r.URL.Path, "/widget.html"):
			_, _ = w.Write([]byte("<p>"))
		case strings.HasSuffix(r.URL.Path, "/sample.json"):
			_, _ = w.Write([]byte("{}"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer hub.Close()
	g := GitHubWidgetsAt(hub.URL, hub.URL)
	ctx := context.Background()
	at := GitHubPlace{Owner: "Ann", Repo: "widgets", Ref: "main", Folder: "my clock"}

	files, origin, err := g.Get(ctx, at, "")
	require.NoError(t, err)
	_, err = widget.Check(files)
	require.NoError(t, err)
	assert.Equal(t, commit, origin.Commit)
	assert.Equal(t, at, PlaceOf(origin), "to look for a newer one there")
	assert.Equal(t, "/repos/Ann/widgets/commits?path=my+clock&per_page=1&sha=main", asked[0])

	// The commit that was looked at, whatever came since
	asked = nil
	_, _, err = g.Get(ctx, at, commit)
	require.NoError(t, err)
	assert.Len(t, asked, len(widget.FileNames()))
	_, _, err = g.Get(ctx, at, "main")
	assert.ErrorContains(t, err, "not a commit")

	for _, other := range []string{"bob/clock", "core/date", "local/clock"} {
		id = other
		_, _, err = g.Get(ctx, at, "")
		assert.ErrorContains(t, err, "has to begin with ann/", other)
	}

	fails := func(at GitHubPlace, why string) {
		t.Helper()
		_, _, err := g.Get(ctx, at, "")
		assert.ErrorContains(t, err, why)
	}
	fails(GitHubPlace{Owner: "Ann", Repo: "widgets"}, "no widget.yaml")
	fails(GitHubPlace{Owner: "Ann", Repo: "widgets", Folder: "none"}, "no such folder")
	fails(GitHubPlace{Owner: "Ann", Repo: "gone"}, "no such public repo")
	fails(GitHubPlace{Owner: "Ann", Repo: "away"}, "can't be reached")
	_, err = g.Latest(ctx, GitHubPlace{Owner: "Ann", Repo: "old"})
	assert.NoError(t, err, "a repo that was renamed")
	status = http.StatusForbidden
	fails(at, "try again in an hour")
	status = http.StatusBadGateway
	fails(at, "error 502")
}

// An account called core or local can't have widgets of that name either.
func TestGitHubAccountsWithOurNames(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "widget.yaml") {
			owner := strings.Split(r.URL.Path, "/")[1]
			_, _ = w.Write([]byte("api: 1\nid: " + owner + "/date\nname: x\nversion: 1.0.0\nsizes: [card]\n"))
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer hub.Close()
	for _, owner := range []string{"core", "local"} {
		_, _, err := GitHubWidgetsAt(hub.URL, hub.URL).Get(context.Background(), GitHubPlace{Owner: owner, Repo: "x"}, strings.Repeat("a", 40))
		assert.Error(t, err, owner)
	}
}

// A widget can be replaced by one of the same version, as while it is made.
func TestPreviewOfAReplacedWidget(t *testing.T) {
	key := func(sample string) [32]byte {
		w, err := widget.Load(fstest.MapFS{
			"widget.yaml": {Data: []byte("api: 1\nid: local/a\nname: A\nversion: 1.0.0\nsizes: [card]\n")},
			"widget.html": {Data: []byte("<p>A</p>")}, "sample.json": {Data: []byte(sample)},
		})
		require.NoError(t, err)
		key, err := previewKey(widget.Page{Items: []widget.Item{{Widget: w}}}, PagePicture{})
		require.NoError(t, err)
		return key
	}
	assert.Equal(t, key(`{}`), key(`{}`))
	assert.NotEqual(t, key(`{}`), key(`{"settings": {}}`))
}
