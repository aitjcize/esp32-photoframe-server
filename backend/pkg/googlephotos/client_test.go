package googlephotos

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

type fakeConfig struct {
	cfg Config
	err error
}

func (f fakeConfig) GetGoogleConfig() (Config, error) { return f.cfg, f.err }

type memStore struct {
	tok     *oauth2.Token
	getErr  error
	saveErr error
	saved   []*oauth2.Token
	cleared bool
}

func (m *memStore) GetToken() (*oauth2.Token, error) { return m.tok, m.getErr }
func (m *memStore) SaveToken(t *oauth2.Token) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.tok = t
	m.saved = append(m.saved, t)
	return nil
}
func (m *memStore) ClearToken() error { m.tok, m.cleared = nil, true; return nil }

var testCfg = Config{ClientID: "cid", ClientSecret: "secret", RedirectURL: "http://cfg/cb", Scopes: []string{"s1", "s2"}}

// fakeGoogle serves both the OAuth token endpoint and the Photos API.
func fakeGoogle(t *testing.T, api http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code") != "good-code" {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			w.Write([]byte(`{"access_token":"at-1","refresh_token":"rt-1","token_type":"Bearer","expires_in":3600}`))
		case "refresh_token":
			assert.Equal(t, "rt-old", r.Form.Get("refresh_token"))
			w.Write([]byte(`{"access_token":"at-refreshed","token_type":"Bearer","expires_in":3600}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	if api != nil {
		mux.HandleFunc("/v1/", api)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	oldEP, oldBase := oauthEndpoint, apiBase
	oauthEndpoint = oauth2.Endpoint{AuthURL: srv.URL + "/auth", TokenURL: srv.URL + "/token"}
	apiBase = srv.URL + "/v1"
	t.Cleanup(func() { oauthEndpoint, apiBase = oldEP, oldBase })
	return srv
}

func TestGetAuthURLUsesConfigAndRequestsOfflineConsent(t *testing.T) {
	fakeGoogle(t, nil)
	c := NewClient(fakeConfig{cfg: testCfg}, &memStore{})

	u, err := url.Parse(c.GetAuthURL("st8"))
	require.NoError(t, err)
	q := u.Query()
	assert.Equal(t, "/auth", u.Path)
	assert.Equal(t, "cid", q.Get("client_id"))
	assert.Equal(t, "http://cfg/cb", q.Get("redirect_uri"))
	assert.Equal(t, "s1 s2", q.Get("scope"))
	assert.Equal(t, "st8", q.Get("state"))
	assert.Equal(t, "offline", q.Get("access_type"))
	assert.Equal(t, "consent", q.Get("prompt"))

	c.SetRedirectURL("http://dynamic/cb")
	u, _ = url.Parse(c.GetAuthURL("x"))
	assert.Equal(t, "http://dynamic/cb", u.Query().Get("redirect_uri"), "a set redirect URL wins over config")
}

func TestGetAuthURLEmptyOnConfigError(t *testing.T) {
	c := NewClient(fakeConfig{err: errors.New("no creds")}, &memStore{})
	assert.Equal(t, "", c.GetAuthURL("s"))
}

func TestExchangeSavesTokenAndResetsCachedClient(t *testing.T) {
	fakeGoogle(t, nil)
	store := &memStore{}
	c := NewClient(fakeConfig{cfg: testCfg}, store)
	c.client = &http.Client{}

	require.NoError(t, c.Exchange("good-code"))
	require.NotNil(t, store.tok)
	assert.Equal(t, "at-1", store.tok.AccessToken)
	assert.Equal(t, "rt-1", store.tok.RefreshToken)
	assert.Nil(t, c.client)
}

func TestExchangeErrors(t *testing.T) {
	fakeGoogle(t, nil)
	t.Run("bad code", func(t *testing.T) {
		store := &memStore{}
		err := NewClient(fakeConfig{cfg: testCfg}, store).Exchange("bad-code")
		assert.Error(t, err)
		assert.Nil(t, store.tok)
	})
	t.Run("config error", func(t *testing.T) {
		err := NewClient(fakeConfig{err: errors.New("cfg")}, &memStore{}).Exchange("good-code")
		assert.EqualError(t, err, "cfg")
	})
	t.Run("store error", func(t *testing.T) {
		err := NewClient(fakeConfig{cfg: testCfg}, &memStore{saveErr: errors.New("disk full")}).Exchange("good-code")
		assert.EqualError(t, err, "disk full")
	})
}

func TestGetClientRefreshesExpiredTokenAndSavesIt(t *testing.T) {
	var gotAuth string
	fakeGoogle(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`{"albums":[]}`))
	})
	store := &memStore{tok: &oauth2.Token{AccessToken: "at-old", RefreshToken: "rt-old", Expiry: time.Now().Add(-time.Hour)}}
	c := NewClient(fakeConfig{cfg: testCfg}, store)

	_, err := c.ListAlbums(5)
	require.NoError(t, err)
	assert.Equal(t, "Bearer at-refreshed", gotAuth)
	require.Len(t, store.saved, 1)
	assert.Equal(t, "at-refreshed", store.saved[0].AccessToken)

	hc1, err := c.GetClient()
	require.NoError(t, err)
	hc2, err := c.GetClient()
	require.NoError(t, err)
	assert.Same(t, hc1, hc2, "the client is cached")
}

func TestGetClientErrors(t *testing.T) {
	_, err := NewClient(fakeConfig{cfg: testCfg}, &memStore{getErr: errors.New("no token")}).GetClient()
	assert.EqualError(t, err, "no token")
	_, err = NewClient(fakeConfig{err: errors.New("cfg")}, &memStore{tok: &oauth2.Token{}}).GetClient()
	assert.EqualError(t, err, "cfg")

	_, err = NewClient(fakeConfig{cfg: testCfg}, &memStore{getErr: errors.New("no token")}).ListAlbums(1)
	assert.Error(t, err)
	_, err = NewClient(fakeConfig{cfg: testCfg}, &memStore{getErr: errors.New("no token")}).ListMediaItems("a", 1)
	assert.Error(t, err)
}

func TestSavingTokenSourcePropagatesErrors(t *testing.T) {
	src := &SavingTokenSource{source: errSource{}, store: &memStore{}}
	_, err := src.Token()
	assert.EqualError(t, err, "refresh failed")

	src = &SavingTokenSource{source: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "a"}), store: &memStore{saveErr: errors.New("save")}}
	_, err = src.Token()
	assert.EqualError(t, err, "save")
}

type errSource struct{}

func (errSource) Token() (*oauth2.Token, error) { return nil, errors.New("refresh failed") }

func TestLogoutClearsTokenAndClient(t *testing.T) {
	store := &memStore{tok: &oauth2.Token{AccessToken: "a"}}
	c := NewClient(fakeConfig{cfg: testCfg}, store)
	c.client = &http.Client{}
	require.NoError(t, c.Logout())
	assert.True(t, store.cleared)
	assert.Nil(t, c.client)
}

func TestIsConnected(t *testing.T) {
	cases := []struct {
		name  string
		store *memStore
		want  bool
	}{
		{"store error", &memStore{getErr: errors.New("x")}, false},
		{"no token", &memStore{}, false},
		{"valid access token", &memStore{tok: &oauth2.Token{AccessToken: "a", Expiry: time.Now().Add(time.Hour)}}, true},
		{"expired with refresh", &memStore{tok: &oauth2.Token{AccessToken: "a", RefreshToken: "r", Expiry: time.Now().Add(-time.Hour)}}, true},
		{"expired without refresh", &memStore{tok: &oauth2.Token{AccessToken: "a", Expiry: time.Now().Add(-time.Hour)}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, NewClient(fakeConfig{cfg: testCfg}, tc.store).IsConnected())
		})
	}
}

func connectedClient(t *testing.T, api http.HandlerFunc) *Client {
	fakeGoogle(t, api)
	store := &memStore{tok: &oauth2.Token{AccessToken: "live", Expiry: time.Now().Add(time.Hour)}}
	return NewClient(fakeConfig{cfg: testCfg}, store)
}

func TestListAlbumsSendsPageSizeAndDecodes(t *testing.T) {
	c := connectedClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/v1/albums", r.URL.Path)
		assert.Equal(t, "25", r.URL.Query().Get("pageSize"))
		assert.Equal(t, "Bearer live", r.Header.Get("Authorization"))
		w.Write([]byte(`{"albums":[{"id":"A1","title":"Trip","mediaItemsCount":"12","coverPhotoBaseUrl":"https://lh/c"}],"nextPageToken":"n"}`))
	})
	albums, err := c.ListAlbums(25)
	require.NoError(t, err)
	require.Len(t, albums, 1)
	assert.Equal(t, Album{ID: "A1", Title: "Trip", MediaItemsCount: "12", CoverPhotoBaseUrl: "https://lh/c"}, albums[0])
}

func TestListAlbumsErrorIncludesBody(t *testing.T) {
	c := connectedClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`scope missing`))
	})
	_, err := c.ListAlbums(1)
	assert.EqualError(t, err, "google photos api returned status: 403, body: scope missing")

	c = connectedClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{`)) })
	_, err = c.ListAlbums(1)
	assert.Error(t, err)
}

func TestListMediaItemsPostsAlbumSearch(t *testing.T) {
	c := connectedClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/v1/mediaItems:search", r.URL.Path)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		body, _ := io.ReadAll(r.Body)
		var got map[string]any
		require.NoError(t, json.Unmarshal(body, &got))
		assert.Equal(t, map[string]any{"albumId": "A1", "pageSize": float64(50)}, got)
		w.Write([]byte(`{"mediaItems":[{"id":"m1","baseUrl":"https://lh/m1","mimeType":"image/jpeg","filename":"a.jpg"}]}`))
	})
	items, err := c.ListMediaItems("A1", 50)
	require.NoError(t, err)
	assert.Equal(t, []MediaItem{{ID: "m1", BaseUrl: "https://lh/m1", MimeType: "image/jpeg", Filename: "a.jpg"}}, items)
}

func TestListMediaItemsErrors(t *testing.T) {
	c := connectedClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	_, err := c.ListMediaItems("A", 1)
	assert.EqualError(t, err, "google photos api returned status: 429")

	c = connectedClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[]`)) })
	_, err = c.ListMediaItems("A", 1)
	assert.Error(t, err)
}

func TestListCallsFailWhenServerUnreachable(t *testing.T) {
	c := connectedClient(t, nil)
	apiBase = "http://127.0.0.1:1/v1"
	_, err := c.ListAlbums(1)
	assert.Error(t, err)
	_, err = c.ListMediaItems("A", 1)
	assert.Error(t, err)
}
