package synology

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	// A trailing slash on the configured URL is trimmed.
	c, err := NewClient(srv.URL+"/", "me", "pw", false)
	require.NoError(t, err)
	return c
}

func TestNewClientInsecureSkipsVerification(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"data":{"list":[]}}`))
	}))
	defer srv.Close()

	secure, err := NewClient(srv.URL, "me", "pw", false)
	require.NoError(t, err)
	_, err = secure.ListAlbums(0, 1)
	assert.Error(t, err, "a self-signed NAS certificate is rejected by default")

	insecure, err := NewClient(srv.URL, "me", "pw", true)
	require.NoError(t, err)
	albums, err := insecure.ListAlbums(0, 1)
	require.NoError(t, err)
	assert.Empty(t, albums)
}

func TestLoginCapturesSessionFromCookiesHeaderAndBody(t *testing.T) {
	var form url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/webapi/auth.cgi", r.URL.Path)
		require.NoError(t, r.ParseForm())
		form = r.PostForm
		http.SetCookie(w, &http.Cookie{Name: "id", Value: "cookie-sid"})
		http.SetCookie(w, &http.Cookie{Name: "did", Value: "device-1"})
		w.Header().Set("X-SYNO-TOKEN", "header-token")
		w.Write([]byte(`{"success":true,"data":{}}`))
	})
	require.NoError(t, c.Login(""))
	assert.Equal(t, "cookie-sid", c.SID)
	assert.Equal(t, "device-1", c.DID)
	assert.Equal(t, "header-token", c.SynoToken)

	assert.Equal(t, "SYNO.API.Auth", form.Get("api"))
	assert.Equal(t, "login", form.Get("method"))
	assert.Equal(t, "me", form.Get("account"))
	assert.Equal(t, "yes", form.Get("enable_device_token"))
	assert.Equal(t, "yes", form.Get("enable_syno_token"))
	assert.False(t, form.Has("otp_code"), "no OTP without a code")
	assert.NotNil(t, c.Jar())
}

func TestLoginBodyOverridesCookieSession(t *testing.T) {
	var otp string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		otp = r.PostForm.Get("otp_code")
		http.SetCookie(w, &http.Cookie{Name: "id", Value: "cookie-sid"})
		w.Header().Set("X-SYNO-TOKEN", "header-token")
		w.Write([]byte(`{"success":true,"data":{"sid":"body-sid","synotoken":"body-token"}}`))
	})
	require.NoError(t, c.Login("654321"))
	assert.Equal(t, "654321", otp)
	assert.Equal(t, "body-sid", c.SID)
	assert.Equal(t, "body-token", c.SynoToken)
}

func TestLoginErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		// DSM's 2FA prompt: code 403 means an OTP is required.
		{"2FA required", http.StatusOK, `{"success":false,"error":{"code":403}}`, "login failed with code: 403"},
		{"bad OTP", http.StatusOK, `{"success":false,"error":{"code":404}}`, "login failed with code: 404"},
		{"bad password", http.StatusOK, `{"success":false,"error":{"code":400}}`, "login failed with code: 400"},
		{"scheme/port mismatch", http.StatusBadRequest, ``, "the HTTPS port 5001 needs https://"},
		{"server error", http.StatusInternalServerError, ``, "auth returned status: 500"},
		{"garbled body", http.StatusOK, `<html>`, "invalid character"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			})
			err := c.Login("")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
			assert.Empty(t, c.SID)
		})
	}
}

func TestLogoutClearsSessionAndSkipsWhenLoggedOut(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		assert.Equal(t, "/webapi/auth.cgi", r.URL.Path)
		assert.Equal(t, "SYNO.API.Auth", r.URL.Query().Get("api"))
	})
	require.NoError(t, c.Logout())
	assert.Equal(t, 0, calls, "no request without a session")

	c.SID = "s"
	require.NoError(t, c.Logout())
	assert.Equal(t, 1, calls)
	assert.Empty(t, c.SID)
}

func TestListAlbumsSendsParamsAndDecodes(t *testing.T) {
	var q url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/webapi/entry.cgi", r.URL.Path)
		q = r.URL.Query()
		w.Write([]byte(`{"success":true,"data":{"list":[{"id":5,"name":"Trip","type":"album"},{"id":6,"name":"Pets","type":"album"}]}}`))
	})
	c.SynoToken = "tok"
	albums, err := c.ListAlbums(100, 50)
	require.NoError(t, err)
	assert.Equal(t, []Album{{ID: 5, Name: "Trip", Type: "album"}, {ID: 6, Name: "Pets", Type: "album"}}, albums)
	assert.Equal(t, "SYNO.Foto.Browse.Album", q.Get("api"))
	assert.Equal(t, "list", q.Get("method"))
	assert.Equal(t, "100", q.Get("offset"))
	assert.Equal(t, "50", q.Get("limit"))
	assert.Equal(t, "tok", q.Get("SynoToken"))
}

func TestListSharedWithMeAlbumsUsesSharingAPI(t *testing.T) {
	var q url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Write([]byte(`{"success":true,"data":{"list":[{"id":9,"name":"Shared","passphrase":"pp"}]}}`))
	})
	albums, err := c.ListSharedWithMeAlbums(0, 10)
	require.NoError(t, err)
	assert.Equal(t, []Album{{ID: 9, Name: "Shared", Passphrase: "pp"}}, albums)
	assert.Equal(t, "SYNO.Foto.Sharing.Misc", q.Get("api"))
	assert.Equal(t, "list_shared_with_me_album", q.Get("method"))
	assert.False(t, q.Has("SynoToken"), "no token param without a token")
}

func TestListPhotosScopesByAlbumOrPassphrase(t *testing.T) {
	cases := []struct {
		name         string
		ref          AlbumRef
		wantAlbumID  string
		wantPass     string
		wantHasAlbum bool
	}{
		{"whole library", AlbumRef{}, "", "", false},
		{"owned album", AlbumRef{ID: 12}, "12", "", true},
		{"shared album", AlbumRef{ID: 12, Passphrase: "pp"}, "", "pp", false},
		{"folder", AlbumRef{FolderID: 7}, "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var q url.Values
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				q = r.URL.Query()
				w.Write([]byte(`{"success":true,"data":{"list":[{"id":1,"filename":"a.jpg","type":"photo","additional":{"resolution":{"width":4000,"height":3000}}}]}}`))
			})
			c.SynoToken = "tok"
			items, err := c.ListPhotos(0, 100, tc.ref)
			require.NoError(t, err)
			require.Len(t, items, 1)
			assert.Equal(t, "a.jpg", items[0].Filename)
			assert.Equal(t, 4000, items[0].Additional.Resolution.Width)
			assert.Equal(t, "SYNO.Foto.Browse.Item", q.Get("api"))
			assert.Equal(t, `["thumbnail","resolution"]`, q.Get("additional"))
			assert.Equal(t, tc.wantHasAlbum, q.Has("album_id"))
			assert.Equal(t, tc.wantAlbumID, q.Get("album_id"))
			assert.Equal(t, tc.wantPass, q.Get("passphrase"))
			if tc.ref.FolderID != 0 {
				assert.Equal(t, "7", q.Get("folder_id"))
			} else {
				assert.False(t, q.Has("folder_id"))
			}
		})
	}
}

func TestListFoldersListsChildrenOfAParent(t *testing.T) {
	var q url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Write([]byte(`{"success":true,"data":{"list":[{"id":1990,"name":"/2021/0918","owner_user_id":2,"parent":1989,"passphrase":"","shared":false}]}}`))
	})
	c.SynoToken = "tok"
	folders, err := c.ListFolders(0, 100, 1989)
	require.NoError(t, err)
	assert.Equal(t, []Folder{{ID: 1990, Name: "/2021/0918", Parent: 1989}}, folders)
	assert.Equal(t, "SYNO.Foto.Browse.Folder", q.Get("api"))
	assert.Equal(t, "list", q.Get("method"))
	assert.Equal(t, "1989", q.Get("id"))
	assert.Equal(t, "tok", q.Get("SynoToken"))

	// No parent: the top-level folders, without an id
	_, err = c.ListFolders(0, 100, 0)
	require.NoError(t, err)
	assert.False(t, q.Has("id"))
}

// listCalls wraps the list endpoints so their shared error handling can
// be checked in one table.
var listCalls = map[string]func(c *Client) error{
	"albums":  func(c *Client) error { _, err := c.ListAlbums(0, 1); return err },
	"shared":  func(c *Client) error { _, err := c.ListSharedWithMeAlbums(0, 1); return err },
	"photos":  func(c *Client) error { _, err := c.ListPhotos(0, 1, AlbumRef{}); return err },
	"folders": func(c *Client) error { _, err := c.ListFolders(0, 1, 0); return err },
}

func TestListCallsErrorHandling(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"http error", http.StatusBadGateway, ``, "api returned status: 502"},
		{"api error", http.StatusOK, `{"success":false,"error":{"code":119}}`, "api call failed with code: 119"},
		{"garbled", http.StatusOK, `{`, "unexpected EOF"},
	}
	for name, call := range listCalls {
		for _, tc := range cases {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tc.status)
					w.Write([]byte(tc.body))
				})
				assert.ErrorContains(t, call(c), tc.wantErr)
			})
		}
		t.Run(name+"/unreachable", func(t *testing.T) {
			c, err := NewClient("http://127.0.0.1:1", "me", "pw", false)
			require.NoError(t, err)
			c.SynoToken = "secret-session-token"
			err = call(c)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "secret-session-token", "the URL's token is redacted")
		})
		t.Run(name+"/bad base URL", func(t *testing.T) {
			c, err := NewClient("http://bad host", "me", "pw", false)
			require.NoError(t, err)
			assert.Error(t, call(c))
		})
	}
}

func TestGetPhotoSizeMappingAndToken(t *testing.T) {
	cases := map[string]string{"small": `"sm"`, "medium": `"m"`, "large": `"xl"`, "": `"xl"`, "huge": `"xl"`}
	for size, want := range cases {
		var q url.Values
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			q = r.URL.Query()
			w.Write([]byte("img"))
		})
		data, err := c.GetPhoto(3, "3_9", size, AlbumRef{}, "tok")
		require.NoError(t, err)
		assert.Equal(t, "img", string(data))
		assert.Equal(t, want, q.Get("size"), "size %q", size)
		assert.Equal(t, `"3_9"`, q.Get("cache_key"))
		assert.Equal(t, `"SYNO.Foto.Thumbnail"`, q.Get("api"))
		assert.Equal(t, "tok", q.Get("SynoToken"))
		assert.False(t, q.Has("album_id"))
	}
}

// DSM says so with 200 and JSON where the photo would be.
func TestAPhotoIsNeverAnErrorAnswer(t *testing.T) {
	body := `{"error":{"code":119},"success":false}`
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) })
	_, err := c.GetPhoto(1, "k", "small", AlbumRef{}, "tok")
	assert.ErrorContains(t, err, "code: 119")
	_, err = c.DownloadPhoto(1)
	assert.ErrorContains(t, err, "code: 119")
}

func TestGetPhotoUnreachable(t *testing.T) {
	c, err := NewClient("http://127.0.0.1:1", "me", "pw", false)
	require.NoError(t, err)
	_, err = c.GetPhoto(1, "k", "small", AlbumRef{}, "tok-secret")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "tok-secret")
}

func TestDownloadPhotoPostsItemID(t *testing.T) {
	var form url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		r.ParseForm()
		form = r.PostForm
		w.Write([]byte("full-res"))
	})
	data, err := c.DownloadPhoto(77)
	require.NoError(t, err)
	assert.Equal(t, "full-res", string(data))
	assert.Equal(t, "SYNO.Foto.Download", form.Get("api"))
	assert.Equal(t, "download", form.Get("method"))
	assert.Equal(t, "[77]", form.Get("item_id"))
	assert.Equal(t, "true", form.Get("force_download"))
}

func TestDownloadPhotoErrors(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, "nope")
	})
	_, err := c.DownloadPhoto(1)
	assert.ErrorContains(t, err, "download returned status: 404")

	dead, err := NewClient("http://127.0.0.1:1", "me", "pw", false)
	require.NoError(t, err)
	_, err = dead.DownloadPhoto(1)
	assert.Error(t, err)
}
