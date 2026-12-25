package service

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
)

func ncJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)), nil))
	return b.Bytes()
}

// pngBomb is a PNG header declaring 30000x30000 pixels with no pixel data.
func pngBomb() []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 30000)
	binary.BigEndian.PutUint32(ihdr[4:], 30000)
	ihdr[8], ihdr[9] = 8, 2 // 8-bit RGB
	chunk := append([]byte("IHDR"), ihdr...)
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// fakeNextcloud is a Memories server with one album "alice/Trip" holding
// file 11, whose full image and preview the test controls.
type fakeNextcloud struct {
	srv       *httptest.Server
	decodable atomic.Value // []byte; nil answers 500
	preview   atomic.Value // []byte; nil answers 500
	revoked   atomic.Int32 // DELETE apppassword calls
	revokedPw atomic.Value // string: the last revoked app password
	albums    atomic.Value // string: the album listing
	dayQuery  atomic.Value // string: the last day photos query
}

func newFakeNextcloud(t *testing.T) *fakeNextcloud {
	t.Helper()
	f := &fakeNextcloud{}
	f.albums.Store(`[{"album_id":1,"cluster_id":"alice/Trip","name":"Trip","user":"alice","count":1}]`)
	const api = "/index.php/apps/memories/api"
	serve := func(w http.ResponseWriter, v atomic.Value) {
		b, _ := v.Load().([]byte)
		if b == nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(b)
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		switch {
		case r.URL.Path == "/ocs/v2.php/core/apppassword" && r.Method == http.MethodDelete:
			f.revokedPw.Store(pass)
			f.revoked.Add(1)
		case user != "alice" || pass != "secret":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == api+"/clusters/albums":
			_, _ = w.Write([]byte(f.albums.Load().(string)))
		case r.URL.Path == api+"/days":
			_, _ = w.Write([]byte(`[{"dayid":20000,"count":1}]`))
		case strings.HasPrefix(r.URL.Path, api+"/days/"):
			f.dayQuery.Store(r.URL.Query().Get("albums"))
			_, _ = w.Write([]byte(`[{"fileid":11,"basename":"a.jpg","mimetype":"image/jpeg","dayid":20000,"w":120,"h":80}]`))
		case strings.HasPrefix(r.URL.Path, api+"/image/decodable/"):
			serve(w, f.decodable)
		case strings.HasPrefix(r.URL.Path, api+"/image/preview/"):
			serve(w, f.preview)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// nextcloudManaged is a Nextcloud connection signed in as alice, served
// through a ConnectionManager.
func nextcloudManaged(t *testing.T, url string) (*NextcloudService, *gorm.DB, model.Connection, *ConnectionManager) {
	t.Helper()
	db := setupGoogleDB(t)
	m := NewConnectionManager(db, nil, nil, nil)
	conn := mkConnection(t, db, model.SourceNextcloudMemories, "Cloud", model.NextcloudConfig{
		URL: url, Username: "alice", AppPassword: "secret",
	})
	svc, err := m.Nextcloud(conn.ID)
	require.NoError(t, err)
	t.Cleanup(svc.Stop)
	return svc, db, conn, m
}

// stubConverter replaces ImageMagick for the test: identity, or a failure.
func stubConverter(t *testing.T, fail bool) {
	t.Helper()
	orig := nextcloudToJPEG
	nextcloudToJPEG = func(b []byte) ([]byte, error) {
		if fail {
			return nil, errors.New("magick failed")
		}
		return b, nil
	}
	t.Cleanup(func() { nextcloudToJPEG = orig })
}

func TestNextcloudDownloadPhotoAndThumbnail(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, _, _, _ := nextcloudManaged(t, f.srv.URL)
	full, prev := ncJPEG(t, 120, 80), ncJPEG(t, 12, 8)
	f.decodable.Store(full)
	f.preview.Store(prev)

	stubConverter(t, false)
	data, err := svc.DownloadPhoto("11")
	require.NoError(t, err)
	assert.Equal(t, full, data)

	thumb, err := svc.GetThumbnail("11", 256)
	require.NoError(t, err)
	assert.Equal(t, prev, thumb)

	// A failed download falls back to the preview.
	f.decodable.Store([]byte(nil))
	data, err = svc.DownloadPhoto("11")
	require.NoError(t, err)
	assert.Equal(t, prev, data)

	// So does a failed conversion; an unconvertible preview is served as is.
	f.decodable.Store(full)
	stubConverter(t, true)
	data, err = svc.DownloadPhoto("11")
	require.NoError(t, err)
	assert.Equal(t, prev, data)

	f.preview.Store([]byte(nil))
	_, err = svc.DownloadPhoto("11")
	assert.ErrorContains(t, err, "preview fallback also failed")
	_, err = svc.GetThumbnail("11", 256)
	assert.Error(t, err)

	_, err = svc.DownloadPhoto("not-a-number")
	assert.ErrorContains(t, err, "invalid nextcloud file id")
	_, err = svc.GetThumbnail("x", 256)
	assert.Error(t, err)
}

func TestNextcloudServiceNeedsCredentials(t *testing.T) {
	db := setupGoogleDB(t)
	conn := mkConnection(t, db, model.SourceNextcloudMemories, "Cloud", model.NextcloudConfig{URL: "http://nc"})
	svc := NewNextcloudService(db, NewConnectionStore(db), conn.ID)
	_, err := svc.DownloadPhoto("1")
	assert.ErrorContains(t, err, "not configured")
	_, err = svc.GetThumbnail("1", 256)
	assert.Error(t, err)
	assert.Error(t, svc.TestConnection())
	assert.Error(t, svc.ImportPhotos())
}

func TestNextcloudSourceServesASyncedPhoto(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, db, conn, m := nextcloudManaged(t, f.srv.URL)
	stubConverter(t, false)
	f.decodable.Store(ncJPEG(t, 120, 80))
	require.NoError(t, svc.SetSyncAlbums([]string{"1"}, false, false, false))
	require.NoError(t, svc.ImportPhotos())

	src := NewNextcloudSource(db, m)
	assert.Equal(t, model.SourceNextcloudMemories, src.Name())
	dev := model.Device{Name: "F", Width: 64, Height: 40, Source: model.SourceNextcloudMemories, ImageConnectionID: &conn.ID, ShowPhotoDate: true}
	require.NoError(t, db.Create(&dev).Error)
	req := &imagesource.Request{Device: &dev, Source: model.SourceNextcloudMemories, Width: 64, Height: 40, NativeWidth: 64, NativeHeight: 40}
	resp, err := src.Fetch(req)
	require.NoError(t, err)
	require.Len(t, resp.ImageIDs, 1)
	assert.Equal(t, image.Rect(0, 0, 120, 80), resp.Image.Bounds())
	require.NotNil(t, resp.PhotoTakenAt)
	assert.True(t, resp.PhotoDateLocal, "shown as the local date it is")

	// A decompression bomb is refused rather than decoded.
	f.decodable.Store(pngBomb())
	f.preview.Store(pngBomb())
	_, err = src.Fetch(req)
	assert.ErrorIs(t, err, imageops.ErrImageTooLarge)

	// Without its connection a photo cannot be loaded.
	var img model.Image
	require.NoError(t, db.First(&img, resp.ImageIDs[0]).Error)
	img.ConnectionID = nil
	_, err = m.NextcloudForImage(img)
	assert.Error(t, err)
	other := uint(9999)
	img.ConnectionID = &other
	_, err = m.NextcloudForImage(img)
	assert.Error(t, err)
}

// The virtual collections each map to their Memories query.
func TestNextcloudFetchVirtualCollections(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, _, _, _ := nextcloudManaged(t, f.srv.URL)
	for _, ext := range []string{model.VirtualAll, model.VirtualFavorites} {
		assets, err := svc.FetchAlbumAssets(model.Album{Kind: model.AlbumKindVirtual, ExternalID: ext})
		require.NoError(t, err, ext)
		require.Len(t, assets, 1, ext)
		assert.Equal(t, "11", assets[0].ExternalID)
	}
	// Day 20000 is 2024-10-04; the fake has no photo on today's date.
	for _, mode := range []string{MemoryModeAll, MemoryModeLatest} {
		setNextcloudConfig(t, svc, func(c *model.NextcloudConfig) { c.MemoryMode = mode })
		_, err := svc.FetchAlbumAssets(model.Album{Kind: model.AlbumKindVirtual, ExternalID: model.VirtualMemories})
		require.NoError(t, err, mode)
	}
	_, err := svc.FetchAlbumAssets(model.Album{Kind: model.AlbumKindVirtual, ExternalID: "__bogus__"})
	assert.ErrorContains(t, err, "unknown virtual album")

	remote, err := svc.ListRemoteAlbums()
	require.NoError(t, err)
	assert.Equal(t, []RemoteAlbum{{ExternalID: "1", Name: "Trip"}}, remote)
}

func TestNextcloudSyncBackend(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, _, conn, _ := nextcloudManaged(t, f.srv.URL)
	assert.Equal(t, conn.ID, svc.ConnectionID())
	assert.Equal(t, model.SourceNextcloudMemories, svc.Source())
	require.NoError(t, svc.SetSyncAlbums([]string{"1"}, false, false, false))

	require.NoError(t, svc.ClearAndResync())
	require.Eventually(t, func() bool {
		n, err := svc.GetPhotoCount()
		return err == nil && n == 1 && !svc.IsSyncing()
	}, 5*time.Second, 10*time.Millisecond)
	assert.Empty(t, svc.LastSyncError())

	require.NoError(t, svc.ClearPhotos())
	n, err := svc.GetPhotoCount()
	require.NoError(t, err)
	assert.Zero(t, n)

	setNextcloudConfig(t, svc, func(c *model.NextcloudConfig) { c.AutoSyncEnabled, c.AutoSyncIntervalMinutes = true, 30 })
	on, every := svc.getAutoSyncConfig()
	assert.True(t, on)
	assert.Equal(t, 30*time.Minute, every)
}

// Signing out forgets the credentials even when the Nextcloud is gone.
func TestNextcloudLogoutWithTheServerGone(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, _, _, _ := nextcloudManaged(t, f.srv.URL)
	f.srv.Close()
	require.NoError(t, svc.Logout())
	_, cfg, err := svc.config()
	require.NoError(t, err)
	assert.Empty(t, cfg.AppPassword)
	assert.Equal(t, f.srv.URL, cfg.URL)
	assert.Zero(t, f.revoked.Load())
}

func TestNextcloudServiceOfADeletedConnection(t *testing.T) {
	db := setupGoogleDB(t)
	svc := NewNextcloudService(db, NewConnectionStore(db), 4242)
	assert.Error(t, svc.Logout())
	assert.False(t, svc.isAutoSyncConfigured())
	on, _ := svc.getAutoSyncConfig()
	assert.False(t, on)
	_, err := svc.ListAlbums()
	assert.Error(t, err)
	_, err = svc.ListRemoteAlbums()
	assert.Error(t, err)
	_, err = svc.FetchAlbumAssets(model.Album{ExternalID: "1"})
	assert.Error(t, err)

	m := NewConnectionManager(db, nil, nil, nil)
	_, err = m.Nextcloud(4242)
	assert.Error(t, err)
	immich := mkConnection(t, db, model.SourceImmich, "I", model.ImmichConfig{URL: "http://x", APIKey: "k"})
	_, err = m.Nextcloud(immich.ID)
	assert.ErrorContains(t, err, "not nextcloud_memories")
}

// An album is kept by its album_id: a rename (a new cluster id) syncs on,
// and an album that is gone fails the sync instead of pruning its photos.
func TestNextcloudAlbumSurvivesARename(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, db, _, _ := nextcloudManaged(t, f.srv.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"1"}, false, false, false))
	require.NoError(t, svc.ImportPhotos())
	assert.Equal(t, "alice/Trip", f.dayQuery.Load())

	f.albums.Store(`[{"album_id":1,"cluster_id":"alice/Trip 2024","name":"Trip 2024","user":"alice","count":1}]`)
	require.NoError(t, svc.ImportPhotos())
	assert.Equal(t, "alice/Trip 2024", f.dayQuery.Load())
	var album model.Album
	require.NoError(t, db.Where("external_id = ?", "1").First(&album).Error)
	assert.Equal(t, "Trip 2024", album.Name, "the new name is picked up")

	f.albums.Store(`[]`)
	assert.ErrorContains(t, svc.ImportPhotos(), "no longer on the Nextcloud")
	n, err := svc.GetPhotoCount()
	require.NoError(t, err)
	assert.Equal(t, int64(1), n, "the photos stay")

	// An album without an album_id is keyed by its cluster id.
	f.albums.Store(`[{"cluster_id":"bob/Party","name":"Party","user":"bob"}]`)
	albums, err := svc.ListAlbums()
	require.NoError(t, err)
	assert.Equal(t, "bob/Party", albums[0].ID)
}

// Edit writes the row and revokes credentials it drops.
func TestNextcloudEdit(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, _, _, _ := nextcloudManaged(t, f.srv.URL)
	c, err := svc.Edit(func(c *model.Connection) error { c.Name = "Family"; return nil })
	require.NoError(t, err)
	assert.Equal(t, "Family", c.Name)
	assert.Zero(t, f.revoked.Load())

	_, err = svc.Edit(func(c *model.Connection) error { return errors.New("bad edit") })
	assert.ErrorContains(t, err, "bad edit")

	_, err = svc.Edit(func(c *model.Connection) error {
		cfg := c.NextcloudConfig()
		cfg.URL, cfg.Username, cfg.AppPassword = "http://elsewhere", "", ""
		return c.EncodeConfig(cfg)
	})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.revoked.Load() == 1 }, 2*time.Second, 5*time.Millisecond)
	assert.Equal(t, "secret", f.revokedPw.Load())

	gone := NewNextcloudService(svc.db, svc.conns, 4242)
	_, err = gone.Edit(func(*model.Connection) error { return nil })
	assert.Error(t, err)
}

// A synced connection can't move to another server; an empty one can.
func TestNextcloudEditRefusesAnotherServerOnceSynced(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, _, _, _ := nextcloudManaged(t, f.srv.URL)
	moveTo := func(u string) error {
		_, err := svc.Edit(func(c *model.Connection) error {
			cfg := c.NextcloudConfig()
			cfg.URL = u
			return c.EncodeConfig(cfg)
		})
		return err
	}
	require.NoError(t, moveTo(f.srv.URL+"/nextcloud"), "empty connection")
	require.NoError(t, moveTo(f.srv.URL))
	require.NoError(t, svc.SetSyncAlbums(nil, false, true, false))
	assert.ErrorIs(t, moveTo("http://other.example"), ErrNextcloudServerChange)
	assert.ErrorIs(t, moveTo(f.srv.URL+"/cloud-b"), ErrNextcloudServerChange, "another installation on the host")
	_, cfg, err := svc.config()
	require.NoError(t, err)
	assert.Equal(t, f.srv.URL, cfg.URL, "nothing changed")
	require.NoError(t, moveTo(f.srv.URL+"/"), "a trailing slash is the same installation")
	require.NoError(t, moveTo(strings.Replace(f.srv.URL, "http://", "https://", 1)), "same host, another scheme")
}

// A frame on "any connection" is served only from signed-in connections.
func TestNextcloudSourceSkipsSignedOutConnections(t *testing.T) {
	f := newFakeNextcloud(t)
	svc, db, conn, m := nextcloudManaged(t, f.srv.URL)
	stubConverter(t, false)
	f.decodable.Store(ncJPEG(t, 120, 80))
	require.NoError(t, svc.SetSyncAlbums([]string{"1"}, false, false, false))
	require.NoError(t, svc.ImportPhotos())

	out := mkConnection(t, db, model.SourceNextcloudMemories, "Old", model.NextcloudConfig{URL: "http://127.0.0.1:1"})
	for i := 0; i < 20; i++ {
		require.NoError(t, db.Create(&model.Image{Source: model.SourceNextcloudMemories, ConnectionID: &out.ID,
			ExternalID: fmt.Sprint(100 + i), Orientation: "landscape"}).Error)
	}
	dev := model.Device{Name: "F", Width: 64, Height: 40, Source: model.SourceNextcloudMemories}
	require.NoError(t, db.Create(&dev).Error)
	src := NewNextcloudSource(db, m)
	for i := 0; i < 5; i++ {
		resp, err := src.Fetch(&imagesource.Request{Device: &dev, Source: model.SourceNextcloudMemories, Width: 64, Height: 40, NativeWidth: 64, NativeHeight: 40})
		require.NoError(t, err)
		var img model.Image
		require.NoError(t, db.First(&img, resp.ImageIDs[0]).Error)
		assert.Equal(t, conn.ID, *img.ConnectionID)
	}
	resp, err := src.Fetch(&imagesource.Request{Source: model.SourceNextcloudMemories, Width: 64, Height: 40, NativeWidth: 64, NativeHeight: 40})
	require.NoError(t, err, "without a device too")
	require.Len(t, resp.ImageIDs, 1)
}
