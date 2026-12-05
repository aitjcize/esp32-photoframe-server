package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// fakeMemories serves the slice of the Memories API the sync uses: one album
// "alice/Trip" with two images and a video, and favorites holding one of the
// album's images plus another.
func fakeMemories(t *testing.T) *httptest.Server {
	t.Helper()
	const api = "/index.php/apps/memories/api"
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		switch {
		case r.URL.Path == api+"/clusters/albums":
			_, _ = w.Write([]byte(`[
				{"album_id":1,"cluster_id":"alice/Trip","name":"Trip","user":"alice","count":3},
				{"album_id":2,"cluster_id":"bob/Party","name":"Party","user":"bob","count":1}
			]`))
		case r.URL.Path == api+"/days":
			_, _ = w.Write([]byte(`[{"dayid":20000,"count":3}]`))
		case strings.HasPrefix(r.URL.Path, api+"/days/"):
			var photos []map[string]any
			switch {
			case q.Get("albums") == "alice/Trip":
				photos = []map[string]any{
					{"fileid": 11, "basename": "a.jpg", "mimetype": "image/jpeg", "dayid": 20000, "w": 4000, "h": 3000},
					{"fileid": 12, "basename": "b.heic", "mimetype": "image/heic", "dayid": 20000, "w": 3000, "h": 4000},
					{"fileid": 13, "basename": "c.mp4", "mimetype": "video/mp4", "dayid": 20000, "isvideo": 1},
				}
			case q.Get("fav") == "1":
				photos = []map[string]any{
					{"fileid": 11, "basename": "a.jpg", "mimetype": "image/jpeg", "dayid": 20000, "w": 4000, "h": 3000},
					{"fileid": 14, "basename": "d.png", "mimetype": "image/png", "dayid": 20000, "w": 100, "h": 100},
				}
			default:
				t.Errorf("unexpected day query %q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(photos)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func nextcloudTestService(t *testing.T, url string) (*NextcloudService, model.Connection) {
	t.Helper()
	db := setupAlbumDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	c := mkConnection(t, db, model.SourceNextcloudMemories, "Nextcloud", model.NextcloudConfig{
		URL: url, Username: "alice", AppPassword: "secret",
	})
	return NewNextcloudService(db, NewConnectionStore(db), c.ID), c
}

func TestNextcloudListAlbumsMarksSharedWithMe(t *testing.T) {
	srv := fakeMemories(t)
	defer srv.Close()
	svc, _ := nextcloudTestService(t, srv.URL)

	albums, err := svc.ListAlbums()
	require.NoError(t, err)
	require.Len(t, albums, 2)
	assert.Equal(t, "1", albums[0].ID)
	assert.False(t, albums[0].SharedWithMe)
	assert.True(t, albums[1].SharedWithMe, "bob's album is shared with alice")

	// Signed in under an alias, ownership is told by the user id.
	setNextcloudConfig(t, svc, func(c *model.NextcloudConfig) { c.Username, c.UserID = "alice@example.com", "alice" })
	albums, err = svc.ListAlbums()
	require.NoError(t, err)
	assert.False(t, albums[0].SharedWithMe)
	assert.True(t, albums[1].SharedWithMe)
}

// An album plus the Favorites collection sync into one deduplicated pool:
// the video is skipped, and the photo in both keeps one image row with two
// memberships. Deselecting the album drops only what Favorites doesn't hold.
func TestNextcloudSyncAlbumAndFavorites(t *testing.T) {
	srv := fakeMemories(t)
	defer srv.Close()
	svc, c := nextcloudTestService(t, srv.URL)
	db := svc.db

	require.NoError(t, svc.SetSyncAlbums([]string{"1"}, true, false, false))
	var albums []model.Album
	require.NoError(t, db.Where("connection_id = ?", c.ID).Order("external_id").Find(&albums).Error)
	require.Len(t, albums, 2)
	assert.Equal(t, model.VirtualFavorites, albums[1].ExternalID)
	assert.Equal(t, "Trip", albums[0].Name, "the album is named from the listing")

	require.NoError(t, svc.ImportPhotos())

	var imgs []model.Image
	require.NoError(t, db.Where("source = ?", model.SourceNextcloudMemories).Order("external_id").Find(&imgs).Error)
	ids := []string{}
	for _, im := range imgs {
		ids = append(ids, im.ExternalID)
		assert.Equal(t, c.ID, *im.ConnectionID)
		assert.NotNil(t, im.PhotoTakenAt, "dated from the day id")
	}
	assert.Equal(t, []string{"11", "12", "14"}, ids, "video skipped, shared photo deduplicated")
	assert.Equal(t, "portrait", imgs[1].Orientation)

	var mems int64
	db.Model(&model.ImageAlbumMembership{}).Where("image_id = ?", imgs[0].ID).Count(&mems)
	assert.Equal(t, int64(2), mems, "photo 11 is in the album and in favorites")

	require.NoError(t, svc.SetSyncAlbums(nil, true, false, false))
	ids = ids[:0]
	db.Model(&model.Image{}).Where("source = ?", model.SourceNextcloudMemories).Order("external_id").Pluck("external_id", &ids)
	assert.Equal(t, []string{"11", "14"}, ids, "only the favorites remain")
}

// The login flow stores the user name and app password Nextcloud hands over,
// and the connection then counts as connected; logging out revokes and
// forgets them.
func TestNextcloudLoginFlowStoresCredentials(t *testing.T) {
	var polls atomic.Int32
	var revoked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/index.php/login/v2":
			_, _ = w.Write([]byte(`{"poll":{"token":"tok","endpoint":"x"},"login":"https://nc/login/v2/flow/1"}`))
		case "/index.php/login/v2/poll":
			if polls.Add(1) < 3 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{"server":"https://nc","loginName":"alice","appPassword":"generated"}`))
		case "/ocs/v2.php/core/apppassword":
			if u, p, _ := r.BasicAuth(); u == "alice" && p == "generated" && r.Method == "DELETE" {
				revoked.Store(true)
			}
		case "/ocs/v2.php/cloud/user":
			_, _ = w.Write([]byte(`{"ocs":{"data":{"id":"alice"}}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	db := setupAlbumDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	c := mkConnection(t, db, model.SourceNextcloudMemories, "Nextcloud", model.NextcloudConfig{URL: srv.URL})
	svc := NewNextcloudService(db, NewConnectionStore(db), c.ID)
	svc.loginHTTP = srv.Client()
	svc.loginPoll = 5 * time.Millisecond

	assert.Equal(t, NextcloudLoginIdle, svc.LoginStatus().State)
	url, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "https://nc/login/v2/flow/1", url)

	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginDone },
		2*time.Second, 5*time.Millisecond, "status: %+v", svc.LoginStatus())
	stored, err := NewConnectionStore(db).Get(c.ID)
	require.NoError(t, err)
	cfg := stored.NextcloudConfig()
	assert.Equal(t, "alice", cfg.Username)
	assert.Equal(t, "generated", cfg.AppPassword)
	assert.Equal(t, srv.URL, cfg.URL, "the URL the user entered is kept")
	assert.Equal(t, "alice", cfg.UserID)

	require.NoError(t, svc.Logout())
	assert.True(t, revoked.Load(), "the app password is revoked on the server")
	stored, _ = NewConnectionStore(db).Get(c.ID)
	assert.Empty(t, stored.NextcloudConfig().AppPassword)
	assert.Equal(t, srv.URL, stored.NextcloudConfig().URL)
}

func TestNextcloudLoginFlowExpires(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.php/login/v2" {
			_, _ = w.Write([]byte(`{"poll":{"token":"tok"},"login":"https://nc/flow"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound) // never granted
	}))
	defer srv.Close()
	db := setupAlbumDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	c := mkConnection(t, db, model.SourceNextcloudMemories, "Nextcloud", model.NextcloudConfig{URL: srv.URL})
	svc := NewNextcloudService(db, NewConnectionStore(db), c.ID)
	svc.loginHTTP = srv.Client()
	svc.loginPoll = 5 * time.Millisecond
	svc.loginDeadline = 50 * time.Millisecond

	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginFailed },
		2*time.Second, 5*time.Millisecond)
	assert.Contains(t, svc.LoginStatus().Error, "expired")
}

func TestNextcloudAutoSyncGate(t *testing.T) {
	srv := fakeMemories(t)
	defer srv.Close()
	svc, c := nextcloudTestService(t, srv.URL)

	assert.False(t, svc.isAutoSyncConfigured(), "nothing picked yet")
	mkConnAlbum(t, svc.db, c, model.VirtualMemories, model.AlbumKindVirtual, true)
	assert.True(t, svc.isAutoSyncConfigured())
}

// revocations records the app passwords a fake Nextcloud was asked to revoke.
type revocations struct {
	mu  sync.Mutex
	pws []string
}

func (v *revocations) record(r *http.Request) {
	if r.Method == http.MethodDelete && r.URL.Path == "/ocs/v2.php/core/apppassword" {
		_, pw, _ := r.BasicAuth()
		v.mu.Lock()
		v.pws = append(v.pws, pw)
		v.mu.Unlock()
	}
}

func (v *revocations) list() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.pws...)
}

// loginFake answers the login flow: grant decides whether a poll hands
// over credentials (app password "late"), and block holds polls until the
// test ends. Revocations land in revoked.
func loginFake(t *testing.T, grant func() bool, block chan struct{}, revoked *revocations) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.php/login/v2":
			_, _ = w.Write([]byte(`{"poll":{"token":"tok"},"login":"https://nc/flow"}`))
		case "/index.php/login/v2/poll":
			if block != nil {
				select {
				case <-block:
				case <-r.Context().Done():
				}
			}
			if grant == nil || !grant() {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{"loginName":"alice","appPassword":"late"}`))
		case "/ocs/v2.php/cloud/user":
			_, _ = w.Write([]byte(`{"ocs":{"data":{"id":"alice"}}}`))
		default:
			if revoked != nil {
				revoked.record(r)
			}
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func loginService(t *testing.T, url string) *NextcloudService {
	t.Helper()
	db := setupAlbumDB(t)
	require.NoError(t, db.AutoMigrate(&model.Connection{}))
	c := mkConnection(t, db, model.SourceNextcloudMemories, "Nextcloud", model.NextcloudConfig{URL: url})
	svc := NewNextcloudService(db, NewConnectionStore(db), c.ID)
	svc.loginPoll = 5 * time.Millisecond
	return svc
}

func storedAppPassword(t *testing.T, svc *NextcloudService) string {
	t.Helper()
	_, cfg, err := svc.config()
	require.NoError(t, err)
	return cfg.AppPassword
}

// Stop aborts a poll in flight rather than waiting for its HTTP timeout.
func TestNextcloudStopAbortsAPollInFlight(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	srv := loginFake(t, nil, block, nil)
	svc := loginService(t, srv.URL)
	svc.loginHTTP = &http.Client{Timeout: time.Minute}

	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	time.Sleep(30 * time.Millisecond) // a poll is now waiting on the server
	svc.Stop()
	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginFailed },
		2*time.Second, 5*time.Millisecond)
	assert.Contains(t, svc.LoginStatus().Error, "cancelled")
}

// cancelAfterPoll fetches a poll's answer in full, then runs cancel before
// handing it over: the credentials arrive after the flow was cancelled.
type cancelAfterPoll struct {
	base   http.RoundTripper
	cancel func()
}

func (c *cancelAfterPoll) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(r)
	if err != nil || r.URL.Path != "/index.php/login/v2/poll" || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	c.cancel()
	return resp, nil
}

// Credentials that arrive after the flow was cancelled are not stored.
func TestNextcloudCancelledFlowStoresNothing(t *testing.T) {
	var revoked revocations
	srv := loginFake(t, func() bool { return true }, nil, &revoked)
	svc := loginService(t, srv.URL)
	svc.loginHTTP = &http.Client{Transport: &cancelAfterPoll{base: http.DefaultTransport, cancel: svc.Stop}}

	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginFailed },
		2*time.Second, 5*time.Millisecond)
	assert.Contains(t, svc.LoginStatus().Error, "cancelled")
	assert.Empty(t, storedAppPassword(t, svc))
	require.Eventually(t, func() bool { return len(revoked.list()) == 1 }, 2*time.Second, 5*time.Millisecond,
		"the unused app password is revoked")
	assert.Equal(t, []string{"late"}, revoked.list())
}

func setNextcloudConfig(t *testing.T, svc *NextcloudService, edit func(*model.NextcloudConfig)) {
	t.Helper()
	c, cfg, err := svc.config()
	require.NoError(t, err)
	edit(&cfg)
	require.NoError(t, c.EncodeConfig(cfg))
	require.NoError(t, svc.conns.Update(&c))
}

// Signing in again revokes the app password it replaces.
func TestNextcloudSignInAgainRevokesTheOldAppPassword(t *testing.T) {
	var revoked revocations
	srv := loginFake(t, func() bool { return true }, nil, &revoked)
	svc := loginService(t, srv.URL)
	svc.loginHTTP = srv.Client()
	setNextcloudConfig(t, svc, func(c *model.NextcloudConfig) { c.Username, c.AppPassword = "alice", "old" })

	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginDone },
		2*time.Second, 5*time.Millisecond)
	assert.Equal(t, "late", storedAppPassword(t, svc))
	require.Eventually(t, func() bool { return len(revoked.list()) == 1 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, []string{"old"}, revoked.list())
}

// Credentials for a URL the connection no longer has are revoked, not kept.
func TestNextcloudURLChangeDuringSignInRevokesTheNewAppPassword(t *testing.T) {
	var revoked revocations
	var svc *NextcloudService
	srv := loginFake(t, func() bool {
		setNextcloudConfig(t, svc, func(c *model.NextcloudConfig) { c.URL = "http://elsewhere" })
		return true
	}, nil, &revoked)
	svc = loginService(t, srv.URL)
	svc.loginHTTP = srv.Client()

	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginFailed },
		2*time.Second, 5*time.Millisecond)
	assert.Contains(t, svc.LoginStatus().Error, "URL changed")
	assert.Empty(t, storedAppPassword(t, svc))
	require.Eventually(t, func() bool { return len(revoked.list()) == 1 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, []string{"late"}, revoked.list())
}

// Deleting a connection revokes its app password; credentials a flow
// receives after that are revoked as well.
func TestNextcloudDeleteRevokesTheAppPassword(t *testing.T) {
	var revoked revocations
	srv := loginFake(t, nil, nil, &revoked)
	db := setupGoogleDB(t)
	m := NewConnectionManager(db, nil, nil, nil)
	conn := mkConnection(t, db, model.SourceNextcloudMemories, "Cloud", model.NextcloudConfig{
		URL: srv.URL, Username: "alice", AppPassword: "in-use",
	})
	_, err := m.Nextcloud(conn.ID)
	require.NoError(t, err)
	require.NoError(t, m.Delete(conn.ID))
	require.Eventually(t, func() bool { return len(revoked.list()) == 1 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, []string{"in-use"}, revoked.list())
}

// Credentials that reach a deleted connection are revoked.
func TestNextcloudCredentialsForADeletedConnectionAreRevoked(t *testing.T) {
	var revoked revocations
	srv := loginFake(t, func() bool { return true }, nil, &revoked)
	svc := loginService(t, srv.URL)
	svc.loginHTTP = srv.Client()
	require.NoError(t, svc.conns.Delete(svc.id))
	_, cfg, _ := svc.config()
	assert.Empty(t, cfg.URL)

	// BeginLogin needs the row; drive the poll directly as if it began before.
	ctx, cancel := context.WithCancel(context.Background())
	l := &nextcloudLogin{state: NextcloudLoginPending, cancel: cancel}
	svc.mu.Lock()
	svc.login = l
	svc.mu.Unlock()
	svc.pollLogin(ctx, srv.Client(), srv.URL, "tok", l)
	assert.Equal(t, NextcloudLoginFailed, svc.LoginStatus().State)
	require.Eventually(t, func() bool { return len(revoked.list()) == 1 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, []string{"late"}, revoked.list())
}

// A new sign-in replaces the earlier one.
func TestNextcloudBeginLoginAgainReplacesTheFirstFlow(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	srv := loginFake(t, nil, block, nil)
	svc := loginService(t, srv.URL)
	svc.loginHTTP = &http.Client{Timeout: time.Minute}

	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	svc.mu.Lock()
	first := svc.login
	svc.mu.Unlock()
	_, err = svc.BeginLogin(context.Background())
	require.NoError(t, err)
	svc.mu.Lock()
	assert.NotSame(t, first, svc.login)
	svc.mu.Unlock()
	assert.Equal(t, NextcloudLoginPending, svc.LoginStatus().State, "the new flow waits")
	svc.Stop()
}

func TestNextcloudBeginLoginErrors(t *testing.T) {
	svc := loginService(t, "")
	_, err := svc.BeginLogin(context.Background())
	assert.ErrorContains(t, err, "enter the Nextcloud URL")

	svc = loginService(t, "http://127.0.0.1:1")
	_, err = svc.BeginLogin(context.Background())
	assert.Error(t, err)
	assert.Equal(t, NextcloudLoginIdle, svc.LoginStatus().State)
}

// Signing out cancels a sign-in still waiting, which would sign back in.
func TestNextcloudLogoutCancelsAPendingFlow(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	srv := loginFake(t, nil, block, nil)
	svc := loginService(t, srv.URL)
	svc.loginHTTP = &http.Client{Timeout: time.Minute}
	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	require.NoError(t, svc.Logout())
	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginFailed },
		2*time.Second, 5*time.Millisecond)
	assert.Contains(t, svc.LoginStatus().Error, "cancelled")
}

// Signing out while a sign-in is still starting voids it.
func TestNextcloudLogoutDuringStartVoidsTheFlow(t *testing.T) {
	var svc *NextcloudService
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.php/login/v2" {
			require.NoError(t, svc.Logout())
			_, _ = w.Write([]byte(`{"poll":{"token":"tok"},"login":"https://nc/flow"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	svc = loginService(t, srv.URL)
	svc.loginHTTP = srv.Client()
	_, err := svc.BeginLogin(context.Background())
	assert.ErrorContains(t, err, "cancelled")
	assert.Equal(t, NextcloudLoginIdle, svc.LoginStatus().State)
}

// A connection with synced photos signs in again only as the same account,
// told apart by user id rather than login name.
func TestNextcloudSignInAsAnotherAccountIsRefusedOnceSynced(t *testing.T) {
	var revoked revocations
	login, userID := "alice@example.com", "alice"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.php/login/v2":
			_, _ = w.Write([]byte(`{"poll":{"token":"tok"},"login":"https://nc/flow"}`))
		case "/index.php/login/v2/poll":
			_, _ = fmt.Fprintf(w, `{"loginName":%q,"appPassword":"new-pw"}`, login)
		case "/ocs/v2.php/cloud/user":
			_, _ = fmt.Fprintf(w, `{"ocs":{"data":{"id":%q}}}`, userID)
		default:
			revoked.record(r)
		}
	}))
	defer srv.Close()
	svc := loginService(t, srv.URL)
	svc.loginHTTP = srv.Client()
	setNextcloudConfig(t, svc, func(c *model.NextcloudConfig) { c.UserID = "alice" })
	mkConnAlbum(t, svc.db, model.Connection{ID: svc.id, Source: model.SourceNextcloudMemories}, model.VirtualAll, model.AlbumKindVirtual, true)
	signIn := func() NextcloudLoginStatus {
		_, err := svc.BeginLogin(context.Background())
		require.NoError(t, err)
		require.Eventually(t, func() bool { return svc.LoginStatus().State != NextcloudLoginPending },
			2*time.Second, 5*time.Millisecond)
		return svc.LoginStatus()
	}

	assert.Equal(t, NextcloudLoginDone, signIn().State, "the same account under an alias")
	assert.Equal(t, "new-pw", storedAppPassword(t, svc))

	setNextcloudConfig(t, svc, func(c *model.NextcloudConfig) { c.AppPassword = "kept" })
	login, userID = "bob", "bob"
	st := signIn()
	assert.Equal(t, NextcloudLoginFailed, st.State)
	assert.Contains(t, st.Error, "another Nextcloud account")
	assert.Equal(t, "kept", storedAppPassword(t, svc))
	require.Eventually(t, func() bool { return len(revoked.list()) > 0 }, 2*time.Second, 5*time.Millisecond)
	assert.Contains(t, revoked.list(), "new-pw", "bob's new app password is revoked")
}

// Without the account's user id the sign-in fails and its password goes.
func TestNextcloudSignInFailsWithoutTheUserID(t *testing.T) {
	var revoked revocations
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.php/login/v2":
			_, _ = w.Write([]byte(`{"poll":{"token":"tok"},"login":"https://nc/flow"}`))
		case "/index.php/login/v2/poll":
			_, _ = w.Write([]byte(`{"loginName":"alice@example.com","appPassword":"pw"}`))
		case "/ocs/v2.php/cloud/user":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			revoked.record(r)
		}
	}))
	defer srv.Close()
	svc := loginService(t, srv.URL)
	svc.loginHTTP = srv.Client()
	_, err := svc.BeginLogin(context.Background())
	require.NoError(t, err)
	require.Eventually(t, func() bool { return svc.LoginStatus().State == NextcloudLoginFailed },
		2*time.Second, 5*time.Millisecond)
	assert.Contains(t, svc.LoginStatus().Error, "signed-in account")
	assert.Empty(t, storedAppPassword(t, svc))
	require.Eventually(t, func() bool { return len(revoked.list()) == 1 }, 2*time.Second, 5*time.Millisecond)
}
