package nextcloud

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// streamZeros writes n bytes without holding them in memory.
func streamZeros(w http.ResponseWriter, n int64) {
	_, _ = io.CopyN(w, zeros{}, n)
}

func TestGetPreviewAndDownloadDecodable(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.RequestURI())
		if r.Header.Get("Accept") != "image/*,*/*" {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		_, _ = w.Write([]byte("img:" + r.URL.Path))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)

	b, err := c.GetPreview(42, 256)
	if err != nil || string(b) != "img:"+memoriesAPI+"/image/preview/42" {
		t.Fatalf("GetPreview = %q, %v", b, err)
	}
	b, err = c.DownloadDecodable(42)
	if err != nil || string(b) != "img:"+memoriesAPI+"/image/decodable/42" {
		t.Fatalf("DownloadDecodable = %q, %v", b, err)
	}
	if want := memoriesAPI + "/image/preview/42?a=1&x=256&y=256"; got[0] != want {
		t.Errorf("preview request = %q, want %q", got[0], want)
	}
}

func TestImageFetchErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/401"):
			w.WriteHeader(http.StatusUnauthorized)
		case strings.HasSuffix(r.URL.Path, "/404"):
			http.Error(w, "no such file", http.StatusNotFound)
		default:
			streamZeros(w, imageops.MaxImageBytes+1)
		}
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)

	if _, err := c.GetPreview(401, 64); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("401: %v", err)
	}
	if _, err := c.DownloadDecodable(404); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Errorf("404: %v", err)
	}
	// A server streaming more than an image may be is cut off, not buffered.
	if _, err := c.DownloadDecodable(1); !errors.Is(err, imageops.ErrImageTooLarge) {
		t.Errorf("oversized body: %v", err)
	}
	// Unreachable server
	dead := newTestClient("http://127.0.0.1:1")
	if _, err := dead.GetPreview(1, 64); err == nil {
		t.Error("unreachable server: no error")
	}
}

func TestGetJSONRefusesAnOversizedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("["))
		streamZeros(w, maxJSONBytes)
	}))
	defer srv.Close()
	_, err := newTestClient(srv.URL).ListAlbums()
	if err == nil || !strings.Contains(err.Error(), "response over") {
		t.Fatalf("err = %v", err)
	}
}

func TestGetJSONRejectsMalformedJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>"))
	}))
	defer srv.Close()
	if _, err := newTestClient(srv.URL).GetDays(Filter{}); err == nil {
		t.Fatal("no error for HTML")
	}
}

func TestNewClientTrimsTheURL(t *testing.T) {
	c := NewClient("https://cloud.example/nextcloud/", "u", "p")
	if c.BaseURL != "https://cloud.example/nextcloud" || c.httpClient == nil || c.downloadClient == nil {
		t.Fatalf("client = %+v", c)
	}
}

// Errors from the day listing or the day photos surface from each query.
func TestTimelineQueriesPropagateErrors(t *testing.T) {
	failPhotos := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == memoriesAPI+"/days" && !failPhotos {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if r.URL.Path == memoriesAPI+"/days" {
			_, _ = w.Write([]byte(`[{"dayid":1,"count":1}]`))
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	if _, err := c.GetPhotos(Filter{}); err == nil {
		t.Error("GetPhotos: no error for a failed day listing")
	}
	if _, err := c.GetOnThisDay(false, time.Now()); err == nil {
		t.Error("GetOnThisDay: no error for a failed day listing")
	}
	failPhotos = true
	if _, err := c.GetPhotos(Filter{}); err == nil {
		t.Error("GetPhotos: no error for failed day photos")
	}
	// Day 1 is 1970-01-02: on that date in a later year it is "on this day".
	if _, err := c.GetOnThisDay(false, time.Date(1990, 1, 2, 9, 0, 0, 0, time.UTC)); err == nil {
		t.Error("GetOnThisDay: no error for failed day photos")
	}
}

func TestRevokeAppPasswordErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	if err := newTestClient(srv.URL).RevokeAppPassword(); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("401: %v", err)
	}
	if err := newTestClient("http://127.0.0.1:1").RevokeAppPassword(); err == nil {
		t.Error("unreachable: no error")
	}
	if err := newTestClient("://bad").RevokeAppPassword(); err == nil {
		t.Error("bad URL: no error")
	}
}

func TestLooseJSONRejectsGarbage(t *testing.T) {
	var p Photo
	if err := json.Unmarshal([]byte(`{"isvideo":"maybe"}`), &p); err == nil {
		t.Error("flexBool accepted \"maybe\"")
	}
	var a Album
	if err := json.Unmarshal([]byte(`{"cluster_id":true}`), &a); err == nil {
		t.Error("ClusterID accepted a bool")
	}
	if err := json.Unmarshal([]byte(`{"cluster_id":42}`), &a); err != nil || a.ClusterID != "42" {
		t.Errorf("numeric cluster id: %q %v", a.ClusterID, err)
	}
}

func TestNewLoginHTTPClient(t *testing.T) {
	if hc := NewLoginHTTPClient(); hc.Timeout == 0 || hc.Transport == nil {
		t.Fatalf("client = %+v", hc)
	}
}

// Without the Photos app Memories has no albums (412); the timeline works.
func TestListAlbumsWithoutThePhotosApp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == memoriesAPI+"/clusters/albums" {
			http.Error(w, "Photos app not enabled", http.StatusPreconditionFailed)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	albums, err := c.ListAlbums()
	if err != nil || len(albums) != 0 {
		t.Fatalf("albums = %v, %v", albums, err)
	}
	if err := c.TestConnection(); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	if _, err := newTestClient("http://127.0.0.1:1").ListAlbums(); err == nil {
		t.Error("unreachable: no error")
	}
}

func TestUserID(t *testing.T) {
	body := `{"ocs":{"data":{"id":"alice"}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)
	if id, err := c.UserID(); err != nil || id != "alice" {
		t.Fatalf("UserID = %q, %v", id, err)
	}
	body = `{"ocs":{"data":{}}}`
	if _, err := c.UserID(); err == nil {
		t.Error("no id: no error")
	}
	if _, err := newTestClient("http://127.0.0.1:1").UserID(); err == nil {
		t.Error("unreachable: no error")
	}
}

// Counts and ids may come as numeric strings.
func TestAlbumsDecodeStringCounts(t *testing.T) {
	var albums []Album
	if err := json.Unmarshal([]byte(`[{"album_id":"7","cluster_id":"a/b","count":"12"},{"album_id":3,"count":null}]`), &albums); err != nil {
		t.Fatal(err)
	}
	if albums[0].AlbumID != 7 || albums[0].Count != 12 || albums[1].AlbumID != 3 || albums[1].Count != 0 {
		t.Fatalf("albums = %+v", albums)
	}
	var d Day
	if err := json.Unmarshal([]byte(`{"dayid":1,"count":"x"}`), &d); err == nil {
		t.Error("a non-numeric count decoded")
	}
}
