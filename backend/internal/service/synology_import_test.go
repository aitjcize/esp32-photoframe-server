package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// photoNAS is a DSM with one album of two photos: 11 reports its resolution,
// 12 reports 0x0 and must be measured from its (portrait) thumbnail.
type photoNAS struct {
	srv        *httptest.Server
	thumbs     atomic.Int32
	logins     atomic.Int32
	logouts    atomic.Int32
	thumbFails atomic.Bool
	// Answers thumbnails as DSM does once the session is gone, until a login
	expired atomic.Bool
}

func newPhotoNAS(t *testing.T) *photoNAS {
	t.Helper()
	n := &photoNAS{}
	thumb := testJPEG(t, 30, 60)
	n.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		q := r.Form
		switch {
		case r.URL.Path == "/webapi/auth.cgi" && q.Get("method") == "login":
			n.logins.Add(1)
			n.expired.Store(false)
			fmt.Fprint(w, `{"success":true,"data":{"sid":"sid-1","synotoken":"tok-1"}}`)
		case r.URL.Path == "/webapi/auth.cgi":
			n.logouts.Add(1)
			fmt.Fprint(w, `{"success":true}`)
		case q.Get("api") == "SYNO.Foto.Browse.Album":
			fmt.Fprint(w, `{"success":true,"data":{"list":[{"id":5,"name":"Trip"}]}}`)
		case q.Get("api") == "SYNO.Foto.Sharing.Misc":
			fmt.Fprint(w, `{"success":true,"data":{"list":[]}}`)
		case q.Get("api") == "SYNO.Foto.Browse.Item":
			assert.Equal(t, "5", q.Get("album_id"))
			fmt.Fprint(w, `{"success":true,"data":{"list":[`+
				`{"id":11,"filename":"wide.jpg","time":1600000000,"additional":{"thumbnail":{"cache_key":"11_a"},"resolution":{"width":400,"height":300}}},`+
				`{"id":12,"filename":"tall.jpg","additional":{"thumbnail":{"xl":"12_x"},"resolution":{"width":0,"height":0}}}]}}`)
		case q.Get("api") == `"SYNO.Foto.Thumbnail"`:
			n.thumbs.Add(1)
			if n.expired.Load() {
				fmt.Fprint(w, `{"error":{"code":119},"success":false}`)
				return
			}
			if n.thumbFails.Load() {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write(thumb)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(n.srv.Close)
	return n
}

func synologyServiceAt(t *testing.T, url string) (*SynologyService, *gorm.DB, model.Connection, *ConnectionManager) {
	t.Helper()
	db := setupGoogleDB(t)
	m := NewConnectionManager(db, nil, nil, nil)
	conn := mkConnection(t, db, model.SourceSynologyPhotos, "DS", model.SynologyConfig{URL: url, Account: "me", Password: "pw"})
	svc, err := m.Synology(conn.ID)
	require.NoError(t, err)
	t.Cleanup(svc.Stop)
	return svc, db, conn, m
}

func TestSynologyImportMeasuresPhotosWithoutAResolution(t *testing.T) {
	nas := newPhotoNAS(t)
	svc, db, _, _ := synologyServiceAt(t, nas.srv.URL)

	require.NoError(t, svc.SetSyncAlbums([]string{"5"}, false))
	require.NoError(t, svc.ImportPhotos())

	var imgs []model.Image
	require.NoError(t, db.Where("source = ?", model.SourceSynologyPhotos).Order("external_id").Find(&imgs).Error)
	require.Len(t, imgs, 2)
	assert.Equal(t, "11", imgs[0].ExternalID)
	assert.Equal(t, "landscape", imgs[0].Orientation)
	assert.Equal(t, "11_a", imgs[0].ThumbnailKey)
	require.NotNil(t, imgs[0].PhotoTakenAt)
	assert.EqualValues(t, 1600000000, imgs[0].PhotoTakenAt.Unix())
	assert.Equal(t, "12", imgs[1].ExternalID)
	assert.Equal(t, 30, imgs[1].Width, "measured from the thumbnail")
	assert.Equal(t, 60, imgs[1].Height)
	assert.Equal(t, "portrait", imgs[1].Orientation)
	assert.Equal(t, "12_x", imgs[1].ThumbnailKey, "falls back to the xl key")
	assert.EqualValues(t, 1, nas.thumbs.Load())

	// A second sync does not measure it again.
	require.NoError(t, svc.ImportPhotos())
	assert.EqualValues(t, 1, nas.thumbs.Load())

	count, err := svc.GetPhotoCount()
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)
	assert.True(t, svc.Connected())
	assert.EqualValues(t, 1, nas.logins.Load(), "the session is reused")

	remote, err := svc.ListRemoteAlbums()
	require.NoError(t, err)
	assert.Equal(t, []RemoteAlbum{{ExternalID: "5", Name: "Trip"}}, remote)
	assert.Equal(t, model.SourceSynologyPhotos, svc.Source())

	require.NoError(t, svc.ClearPhotos())
	count, _ = svc.GetPhotoCount()
	assert.Zero(t, count)
}

func TestSynologyImportKeepsUnmeasurablePhotos(t *testing.T) {
	nas := newPhotoNAS(t)
	nas.thumbFails.Store(true)
	svc, db, _, _ := synologyServiceAt(t, nas.srv.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"5"}, false))
	require.NoError(t, svc.ImportPhotos())
	var tall model.Image
	require.NoError(t, db.Where("external_id = ?", "12").First(&tall).Error)
	assert.Zero(t, tall.Width)
}

func TestSynologyThumbnailsSignInAgainWhenTheSessionIsGone(t *testing.T) {
	nas := newPhotoNAS(t)
	svc, _, _, _ := synologyServiceAt(t, nas.srv.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"5"}, false))
	require.NoError(t, svc.ImportPhotos())
	logins := nas.logins.Load()

	nas.expired.Store(true)
	data, err := svc.GetPhoto(11, "", "small")
	require.NoError(t, err)
	assert.Equal(t, testJPEG(t, 30, 60), data)
	assert.Equal(t, logins+1, nas.logins.Load())
}

func TestSynologyFetchAlbumAssetsRejectsANonNumericAlbum(t *testing.T) {
	nas := newPhotoNAS(t)
	svc, _, _, _ := synologyServiceAt(t, nas.srv.URL)
	_, err := svc.FetchAlbumAssets(model.Album{ExternalID: "abc"})
	assert.Error(t, err)
}

func TestSynologyServiceWithoutCredentials(t *testing.T) {
	svc, _, _, _ := synologyServiceAt(t, "")
	assert.ErrorContains(t, svc.ImportPhotos(), "credentials not configured")
	_, err := svc.ListAlbums()
	assert.Error(t, err)
	_, err = svc.GetPhoto(1, "k", "small")
	assert.Error(t, err)
	assert.False(t, svc.Connected())
}

func TestSynologyDownloadAndLogout(t *testing.T) {
	nas := newPhotoNAS(t)
	svc, _, conn, m := synologyServiceAt(t, nas.srv.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"5"}, false))
	require.NoError(t, svc.ImportPhotos())

	data, err := svc.DownloadPhoto(11)
	require.NoError(t, err)
	assert.NotEmpty(t, data)
	// A photo the DB does not know is still fetched by id.
	data, err = svc.GetPhoto(99, "99_k", "small")
	require.NoError(t, err)
	assert.NotEmpty(t, data)

	require.NoError(t, svc.Logout())
	assert.False(t, svc.Connected())
	assert.EqualValues(t, 1, nas.logouts.Load())
	row, err := m.Store().Get(conn.ID)
	require.NoError(t, err)
	assert.Empty(t, row.SynologyState().SID)
}

func TestSynologySourceServesASyncedPhoto(t *testing.T) {
	nas := newPhotoNAS(t)
	svc, db, conn, m := synologyServiceAt(t, nas.srv.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"5"}, false))
	require.NoError(t, svc.ImportPhotos())

	src := NewSynologyPhotosSource(db, m)
	assert.Equal(t, model.SourceSynologyPhotos, src.Name())
	dev := model.Device{Name: "F", Width: 64, Height: 40, Source: model.SourceSynologyPhotos, ImageConnectionID: &conn.ID}
	require.NoError(t, db.Create(&dev).Error)
	resp, err := src.Fetch(&imagesource.Request{Device: &dev, Source: dev.Source, Width: 64, Height: 40, NativeWidth: 64, NativeHeight: 40})
	require.NoError(t, err)
	require.Len(t, resp.ImageIDs, 1)
	assert.NotNil(t, resp.Image)
}

func TestSynologyAutoSyncConfig(t *testing.T) {
	db := setupGoogleDB(t)
	m := NewConnectionManager(db, nil, nil, nil)
	conn := mkConnection(t, db, model.SourceSynologyPhotos, "DS", model.SynologyConfig{URL: "http://x", Account: "a", Password: "p", AutoSyncEnabled: true, AutoSyncIntervalMinutes: 45})
	svc, err := m.Synology(conn.ID)
	require.NoError(t, err)
	defer svc.Stop()
	on, every := svc.getAutoSyncConfig()
	assert.True(t, on)
	assert.Equal(t, "45m0s", every.String())
	assert.Equal(t, conn.ID, svc.ConnectionID())
}
