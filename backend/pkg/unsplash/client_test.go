package unsplash

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fakeAPI(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	old := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = old })
	return New("unsplash-key")
}

func TestSearchSendsClientIDAndContentFilterAndDecodes(t *testing.T) {
	c := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/search/photos", r.URL.Path)
		assert.Equal(t, "Client-ID unsplash-key", r.Header.Get("Authorization"))
		q := r.URL.Query()
		assert.Equal(t, "mountain lake", q.Get("query"))
		assert.Equal(t, "10", q.Get("per_page"))
		assert.Equal(t, "2", q.Get("page"))
		assert.Equal(t, "high", q.Get("content_filter"))
		w.Write([]byte(`{"total":77,"results":[{"id":"abc","width":6000,"height":4000,"urls":{"raw":"https://u/raw","regular":"https://u/reg"},"links":{"download_location":"https://api/dl"},"user":{"name":"Bo"}}]}`))
	})
	photos, total, err := c.Search("mountain lake", 10, 2)
	require.NoError(t, err)
	assert.Equal(t, 77, total)
	require.Len(t, photos, 1)
	p := photos[0]
	assert.Equal(t, "abc", p.ID)
	assert.Equal(t, 6000, p.Width)
	assert.Equal(t, 4000, p.Height)
	assert.Equal(t, "https://u/raw", p.URLs.Raw)
	assert.Equal(t, "https://u/reg", p.URLs.Regular)
	assert.Equal(t, "https://api/dl", p.Links.DownloadLocation)
	assert.Equal(t, "Bo", p.User.Name)
}

func TestSearchClampsPaging(t *testing.T) {
	cases := []struct {
		perPage, page       int
		wantPerPage, wantPg string
	}{
		{0, 0, "30", "1"},
		{31, -2, "30", "1"},
		{30, 4, "30", "4"},
		{5, 1, "5", "1"},
	}
	for _, tc := range cases {
		var gotPer, gotPage string
		c := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			gotPer, gotPage = r.URL.Query().Get("per_page"), r.URL.Query().Get("page")
			w.Write([]byte(`{"results":[]}`))
		})
		_, _, err := c.Search("q", tc.perPage, tc.page)
		require.NoError(t, err)
		assert.Equal(t, tc.wantPerPage, gotPer, "perPage %d", tc.perPage)
		assert.Equal(t, tc.wantPg, gotPage, "page %d", tc.page)
	}
}

func TestSearchErrors(t *testing.T) {
	t.Run("non-200 status", func(t *testing.T) {
		c := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		})
		_, _, err := c.Search("q", 1, 1)
		assert.EqualError(t, err, "unsplash search: status 403")
	})
	t.Run("malformed body", func(t *testing.T) {
		c := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`not json`))
		})
		_, _, err := c.Search("q", 1, 1)
		assert.Error(t, err)
	})
	t.Run("transport failure", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		old := apiBase
		apiBase = srv.URL
		t.Cleanup(func() { apiBase = old })
		_, _, err := New("k").Search("q", 1, 1)
		assert.Error(t, err)
	})
	t.Run("invalid base URL", func(t *testing.T) {
		old := apiBase
		apiBase = "http://bad host"
		t.Cleanup(func() { apiBase = old })
		_, _, err := New("k").Search("q", 1, 1)
		assert.Error(t, err)
	})
}
