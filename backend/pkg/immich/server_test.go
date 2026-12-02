package immich

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewClientTrimsTheBaseURL(t *testing.T) {
	c := NewClient("http://immich:2283/", "k")
	assert.Equal(t, "http://immich:2283", c.BaseURL)
	assert.Equal(t, "k", c.APIKey)
}

func TestTestConnection(t *testing.T) {
	cases := []struct {
		status  int
		wantErr string
	}{
		{http.StatusOK, ""},
		{http.StatusUnauthorized, "invalid API key"},
		{http.StatusBadGateway, "server returned status: 502"},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/users/me", r.URL.Path)
			assert.Equal(t, "key", r.Header.Get("x-api-key"))
			w.WriteHeader(tc.status)
		}))
		err := NewClient(srv.URL, "key").TestConnection()
		if tc.wantErr == "" {
			assert.NoError(t, err)
		} else {
			assert.EqualError(t, err, tc.wantErr)
		}
		srv.Close()
	}
	assert.Error(t, NewClient("http://127.0.0.1:1", "key").TestConnection())
}

func TestListAlbums(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("x-api-key") {
		case "good":
			w.Write([]byte(`[{"id":"a","albumName":"Trip","assetCount":4}]`))
		case "garbled":
			w.Write([]byte(`{`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	albums, err := NewClient(srv.URL, "good").ListAlbums()
	require.NoError(t, err)
	assert.Equal(t, []Album{{ID: "a", AlbumName: "Trip", AssetCount: 4}}, albums)

	_, err = NewClient(srv.URL, "bad").ListAlbums()
	assert.ErrorContains(t, err, "403")
	_, err = NewClient(srv.URL, "garbled").ListAlbums()
	assert.Error(t, err)
	_, err = NewClient("http://127.0.0.1:1", "good").ListAlbums()
	assert.Error(t, err)
}

func TestGetThumbnailRetriesWithoutEditedOn400(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		if r.URL.Query().Has("edited") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write([]byte("thumb"))
	}))
	defer srv.Close()

	data, err := NewClient(srv.URL, "k").GetThumbnail("a1", "preview")
	require.NoError(t, err)
	assert.Equal(t, "thumb", string(data))
	assert.Equal(t, []string{
		"/api/assets/a1/thumbnail?size=preview&edited=true",
		"/api/assets/a1/thumbnail?size=preview",
	}, paths)
}

func TestGetAlbumAssetsErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/albums/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`not json`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL, "k").GetAlbumAssets("missing")
	assert.ErrorContains(t, err, "404")
	_, err = NewClient(srv.URL, "k").GetAlbumAssets("garbled")
	assert.Error(t, err)
}
