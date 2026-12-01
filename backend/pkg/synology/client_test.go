package synology

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// DSM stores thumbnails under a unit_id that differs from the item id for many
// newer items. type "unit" looks the id up as a unit, so passing the item id
// there 404s; type "item" resolves the item's own thumbnail.
func TestGetPhotoRequestsByItemType(t *testing.T) {
	// Mirrors a real DSM 7.4 item: id 238228, thumbnail unit_id 236492.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id := q.Get("id")
		switch {
		case q.Get("type") == `"item"` && id == "238228",
			q.Get("type") == `"unit"` && id == "236492":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("jpeg"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, "user", "pass", false)
	require.NoError(t, err)

	data, err := c.GetPhoto(238228, "236492_1773509412", "small", AlbumRef{ID: 344}, "")
	require.NoError(t, err)
	assert.Equal(t, "jpeg", string(data))
}

func TestItemDecodesThumbnailCacheKey(t *testing.T) {
	raw := `{"id":238228,"type":"live","additional":{"thumbnail":{"m":"ready","xl":"ready","preview":"broken","sm":"ready","cache_key":"236492_1773509412","unit_id":236492}}}`
	var it Item
	require.NoError(t, json.Unmarshal([]byte(raw), &it))
	assert.Equal(t, "236492_1773509412", it.Additional.Thumbnail.CacheKey)
	assert.Equal(t, 236492, it.Additional.Thumbnail.UnitID)
	assert.Equal(t, "ready", it.Additional.Thumbnail.XL)
	assert.Equal(t, "ready", it.Additional.Thumbnail.S)
}

// Shared albums are reached by passphrase alone: DSM answers 404 to a
// thumbnail request that also carries album_id.
func TestGetPhotoSendsPassphraseInsteadOfAlbumID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("passphrase") == `"pass7"` && !q.Has("album_id") {
			w.Write([]byte("jpeg"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, "user", "pass", false)
	require.NoError(t, err)

	data, err := c.GetPhoto(900, "900_1", "small", AlbumRef{ID: 7, Passphrase: "pass7"}, "")
	require.NoError(t, err)
	assert.Equal(t, "jpeg", string(data))
}

// The password is POSTed, never put in a URL: a failed request's error
// (which reaches API responses and logs) and the NAS's access log quote it.
func TestLoginPostsThePasswordAndKeepsItOutOfErrors(t *testing.T) {
	var method, query, form string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, query = r.Method, r.URL.RawQuery
		_ = r.ParseForm()
		form = r.PostForm.Get("passwd")
		_, _ = w.Write([]byte(`{"success":true,"data":{"sid":"s"}}`))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, "me", "hunter2", false)
	require.NoError(t, err)
	_ = c.Login("")
	assert.Equal(t, http.MethodPost, method)
	assert.NotContains(t, query, "hunter2")
	assert.Equal(t, "hunter2", form)

	dead, err := NewClient("http://127.0.0.1:1", "me", "hunter2", false)
	require.NoError(t, err)
	err = dead.Login("123456")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "hunter2")
	assert.NotContains(t, err.Error(), "123456")
}

// A failed photo request names the server, not the URL: its query carries the
// session token and a shared album's passphrase.
func TestGetPhotoErrorLeavesOutTokenAndPassphrase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, "user", "pass", false)
	require.NoError(t, err)
	_, err = c.GetPhoto(1, "1_2", "small", AlbumRef{Passphrase: "secret-pass"}, "secret-token")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret-token")
	assert.NotContains(t, err.Error(), "secret-pass")
	assert.Contains(t, err.Error(), "404")
}
