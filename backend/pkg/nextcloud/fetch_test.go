package nextcloud

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
