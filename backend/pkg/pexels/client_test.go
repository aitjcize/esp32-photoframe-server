package pexels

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
	apiBase = srv.URL + "/v1"
	t.Cleanup(func() { apiBase = old })
	return New("pexels-key")
}

func TestSearchSendsQueryAndKeyAndDecodesPhotos(t *testing.T) {
	c := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/search", r.URL.Path)
		assert.Equal(t, "pexels-key", r.Header.Get("Authorization"))
		q := r.URL.Query()
		assert.Equal(t, "red fox", q.Get("query"))
		assert.Equal(t, "20", q.Get("per_page"))
		assert.Equal(t, "3", q.Get("page"))
		w.Write([]byte(`{"total_results":321,"photos":[{"id":42,"width":4000,"height":3000,"photographer":"Ann","src":{"original":"https://img/o.jpg","large2x":"https://img/l2.jpg","large":"https://img/l.jpg"}}]}`))
	})
	photos, total, err := c.Search("red fox", 20, 3)
	require.NoError(t, err)
	assert.Equal(t, 321, total)
	require.Len(t, photos, 1)
	p := photos[0]
	assert.Equal(t, 42, p.ID)
	assert.Equal(t, 4000, p.Width)
	assert.Equal(t, 3000, p.Height)
	assert.Equal(t, "Ann", p.Photographer)
	assert.Equal(t, "https://img/o.jpg", p.Src.Original)
	assert.Equal(t, "https://img/l2.jpg", p.Src.Large2x)
	assert.Equal(t, "https://img/l.jpg", p.Src.Large)
}

func TestSearchClampsPaging(t *testing.T) {
	cases := []struct {
		perPage, page       int
		wantPerPage, wantPg string
	}{
		{0, 0, "80", "1"},
		{-5, -1, "80", "1"},
		{81, 2, "80", "2"},
		{80, 1, "80", "1"},
		{1, 9, "1", "9"},
	}
	for _, tc := range cases {
		var gotPer, gotPage string
		c := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			gotPer, gotPage = r.URL.Query().Get("per_page"), r.URL.Query().Get("page")
			w.Write([]byte(`{"photos":[]}`))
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
			w.WriteHeader(http.StatusUnauthorized)
		})
		_, _, err := c.Search("q", 1, 1)
		assert.EqualError(t, err, "pexels search: status 401")
	})
	t.Run("malformed body", func(t *testing.T) {
		c := fakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"photos":`))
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

func TestNewSetsTimeout(t *testing.T) {
	c := New("k")
	assert.Equal(t, "k", c.APIKey)
	assert.NotZero(t, c.HTTP.Timeout)
}
