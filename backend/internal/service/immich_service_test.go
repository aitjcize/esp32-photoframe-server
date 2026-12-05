package service

import (
	"encoding/json"
	"image"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// fakeImmichServer is an Immich server with one real album (two photos and a
// video), favorites, a full library and two years of memories. It answers
// only the key "ik"; originals fail when failOriginal is set.
type fakeImmichServer struct {
	srv          *httptest.Server
	failOriginal atomic.Bool
	searches     atomic.Int32
}

func immichAsset(id, typ, name, taken string, w, h int) map[string]any {
	return map[string]any{
		"id": id, "type": typ, "originalFileName": name, "localDateTime": "2020-01-01T00:00:00.000Z",
		"exifInfo": map[string]any{"exifImageWidth": w, "exifImageHeight": h, "dateTimeOriginal": taken},
	}
}

func newFakeImmichServer(t *testing.T) *fakeImmichServer {
	t.Helper()
	f := &fakeImmichServer{}
	photo := testJPEG(t, 80, 120)
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ik" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		enc := json.NewEncoder(w)
		switch {
		case r.URL.Path == "/api/users/me":
			w.Write([]byte(`{}`))
		case r.URL.Path == "/api/albums":
			w.Write([]byte(`[{"id":"al1","albumName":"Trip","assetCount":3}]`))
		case r.URL.Path == "/api/albums/al1":
			enc.Encode(map[string]any{"id": "al1", "albumName": "Trip", "assetCount": 3, "assets": []any{
				immichAsset("a1", "IMAGE", "a1.jpg", "2021-06-07T08:09:10.000Z", 80, 120),
				immichAsset("a2", "IMAGE", "a2.jpg", "", 120, 80),
				immichAsset("v1", "VIDEO", "v1.mp4", "", 1920, 1080),
				immichAsset("raw", "IMAGE", "raw.dng", "", 100, 100),
			}})
		case r.URL.Path == "/api/search/metadata":
			f.searches.Add(1)
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			items := []any{immichAsset("lib1", "IMAGE", "lib1.jpg", "", 10, 10)}
			if body["isFavorite"] == true {
				items = []any{immichAsset("fav1", "IMAGE", "fav1.jpg", "", 10, 10)}
			}
			enc.Encode(map[string]any{"assets": map[string]any{"items": items, "nextPage": nil}})
		case r.URL.Path == "/api/memories":
			enc.Encode([]any{
				map[string]any{"id": "m1", "data": map[string]any{"year": 2023}, "assets": []any{immichAsset("mem23", "IMAGE", "m.jpg", "", 10, 10)}},
				map[string]any{"id": "m2", "data": map[string]any{"year": 2019}, "assets": []any{immichAsset("mem19", "IMAGE", "n.jpg", "", 10, 10)}},
			})
		case strings.HasSuffix(r.URL.Path, "/original"):
			if f.failOriginal.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Write(photo)
		case strings.HasSuffix(r.URL.Path, "/thumbnail"):
			w.Write(photo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func immichService(t *testing.T, cfg model.ImmichConfig) (*ImmichService, *gorm.DB, model.Connection, *ConnectionManager) {
	t.Helper()
	db := setupGoogleDB(t)
	m := NewConnectionManager(db, nil, nil, nil)
	conn := mkConnection(t, db, model.SourceImmich, "NAS", cfg)
	svc, err := m.Immich(conn.ID)
	require.NoError(t, err)
	t.Cleanup(svc.Stop)
	return svc, db, conn, m
}

func syncedExternalIDs(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var ids []string
	require.NoError(t, db.Model(&model.Image{}).Where("source = ?", model.SourceImmich).Order("external_id").Pluck("external_id", &ids).Error)
	return ids
}

func TestImmichServiceListsAndImportsSelectedAlbums(t *testing.T) {
	f := newFakeImmichServer(t)
	svc, db, conn, _ := immichService(t, model.ImmichConfig{URL: f.srv.URL, APIKey: "ik"})

	require.NoError(t, svc.TestConnection())
	albums, err := svc.ListAlbums()
	require.NoError(t, err)
	require.Len(t, albums, 1)
	assert.Equal(t, "Trip", albums[0].AlbumName)
	remote, err := svc.ListRemoteAlbums()
	require.NoError(t, err)
	assert.Equal(t, []RemoteAlbum{{ExternalID: "al1", Name: "Trip"}}, remote)
	assert.Equal(t, model.SourceImmich, svc.Source())
	assert.Equal(t, conn.ID, svc.ConnectionID())

	require.NoError(t, svc.SetSyncAlbums([]string{"al1", ""}, true, false, false))
	require.NoError(t, svc.ImportPhotos())
	// Videos and RAW files are skipped.
	assert.Equal(t, []string{"a1", "a2", "fav1"}, syncedExternalIDs(t, db))

	var a1 model.Image
	require.NoError(t, db.Where("external_id = ?", "a1").First(&a1).Error)
	assert.Equal(t, "portrait", a1.Orientation)
	require.NotNil(t, a1.PhotoTakenAt)
	assert.Equal(t, 2021, a1.PhotoTakenAt.Year(), "EXIF date wins over the local date")
	assert.False(t, a1.PhotoDateLocal, "an EXIF date is an instant, converted to the frame's timezone")
	var a2 model.Image
	require.NoError(t, db.Where("external_id = ?", "a2").First(&a2).Error)
	require.NotNil(t, a2.PhotoTakenAt)
	assert.Equal(t, 2020, a2.PhotoTakenAt.Year(), "falls back to the local date")
	assert.True(t, a2.PhotoDateLocal, "the local date is shown as is")

	count, err := svc.GetPhotoCount()
	require.NoError(t, err)
	assert.EqualValues(t, 3, count)

	// Switching to the whole library drops the album's photos.
	require.NoError(t, svc.SetSyncAlbums(nil, false, true, false))
	require.NoError(t, svc.ImportPhotos())
	assert.Equal(t, []string{"lib1"}, syncedExternalIDs(t, db))

	require.NoError(t, svc.ClearPhotos())
	count, _ = svc.GetPhotoCount()
	assert.Zero(t, count)
}

func TestImmichServiceMemoriesHonorTheMemoryMode(t *testing.T) {
	f := newFakeImmichServer(t)
	cases := []struct {
		mode string
		want []string
	}{
		{"", []string{"mem19", "mem23"}},
		{MemoryModeLatest, []string{"mem23"}},
	}
	for _, tc := range cases {
		t.Run("mode "+tc.mode, func(t *testing.T) {
			svc, db, _, _ := immichService(t, model.ImmichConfig{URL: f.srv.URL, APIKey: "ik", MemoryMode: tc.mode})
			require.NoError(t, svc.SetSyncAlbums(nil, false, false, true))
			require.NoError(t, svc.ImportPhotos())
			assert.Equal(t, tc.want, syncedExternalIDs(t, db))
		})
	}
}

func TestImmichServiceWithoutCredentials(t *testing.T) {
	svc, _, _, _ := immichService(t, model.ImmichConfig{})
	assert.ErrorContains(t, svc.TestConnection(), "credentials not configured")
	_, err := svc.ListAlbums()
	assert.Error(t, err)
	assert.Error(t, svc.ImportPhotos())
	_, err = svc.GetPhoto("a", "thumbnail")
	assert.Error(t, err)
	_, err = svc.DownloadOriginal("a")
	assert.Error(t, err)
	_, err = svc.FetchAlbumAssets(model.Album{ExternalID: "al1"})
	assert.Error(t, err)
}

func TestImmichServiceRejectsAWrongKey(t *testing.T) {
	f := newFakeImmichServer(t)
	svc, _, _, _ := immichService(t, model.ImmichConfig{URL: f.srv.URL, APIKey: "wrong"})
	assert.Error(t, svc.TestConnection())
	// Album names are best-effort: the selection is still stored, by id.
	require.NoError(t, svc.SetSyncAlbums([]string{"al1"}, false, false, false))
}

func TestImmichFetchAlbumAssetsRejectsUnknownVirtualAlbums(t *testing.T) {
	f := newFakeImmichServer(t)
	svc, _, _, _ := immichService(t, model.ImmichConfig{URL: f.srv.URL, APIKey: "ik"})
	_, err := svc.FetchAlbumAssets(model.Album{Kind: model.AlbumKindVirtual, ExternalID: "__bogus__"})
	assert.ErrorContains(t, err, "unknown virtual album")
}

func TestImmichDownloadPhotoConvertsOrFallsBackToPreview(t *testing.T) {
	f := newFakeImmichServer(t)
	svc, _, _, _ := immichService(t, model.ImmichConfig{URL: f.srv.URL, APIKey: "ik"})

	if _, err := exec.LookPath("magick"); err == nil {
		data, err := svc.DownloadPhoto("a1")
		require.NoError(t, err)
		img, _, err := image.Decode(strings.NewReader(string(data)))
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 80, 120), img.Bounds())
	}

	f.failOriginal.Store(true)
	data, err := svc.DownloadPhoto("a1")
	require.NoError(t, err, "the preview stands in for a failed original")
	assert.NotEmpty(t, data)

	thumb, err := svc.GetPhoto("a1", "thumbnail")
	require.NoError(t, err)
	assert.Equal(t, data, thumb)

	f.srv.Close()
	_, err = svc.DownloadPhoto("a1")
	assert.ErrorContains(t, err, "preview fallback also failed")
}

func TestImmichSourceServesASyncedPhoto(t *testing.T) {
	f := newFakeImmichServer(t)
	svc, db, conn, m := immichService(t, model.ImmichConfig{URL: f.srv.URL, APIKey: "ik"})
	f.failOriginal.Store(true) // the preview path needs no ImageMagick
	require.NoError(t, svc.SetSyncAlbums([]string{"al1"}, false, false, false))
	require.NoError(t, svc.ImportPhotos())

	src := NewImmichSource(db, m)
	assert.Equal(t, model.SourceImmich, src.Name())
	dev := model.Device{Name: "F", Width: 64, Height: 40, Source: model.SourceImmich, ImageConnectionID: &conn.ID}
	require.NoError(t, db.Create(&dev).Error)
	resp, err := src.Fetch(&imagesource.Request{Device: &dev, Source: model.SourceImmich, Width: 64, Height: 40, NativeWidth: 64, NativeHeight: 40})
	require.NoError(t, err)
	require.Len(t, resp.ImageIDs, 1)
	assert.NotNil(t, resp.Image)

	// The connection gone, its photos cannot be loaded.
	var img model.Image
	require.NoError(t, db.First(&img, resp.ImageIDs[0]).Error)
	other := uint(9999)
	img.ConnectionID = &other
	_, err = m.ImmichForImage(img)
	assert.Error(t, err)
}

func TestParseImmichDate(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"2024-02-03T04:05:06.789Z", "2024-02-03T04:05:06Z"},
		{"2024-02-03T04:05:06+08:00", "2024-02-02T20:05:06Z"},
		{"2024-02-03T04:05:06", "2024-02-03T04:05:06Z"},
		{"03/02/2024", ""},
	}
	for _, tc := range cases {
		got := parseImmichDate(tc.in)
		if tc.want == "" {
			assert.Nil(t, got, tc.in)
			continue
		}
		require.NotNil(t, got, tc.in)
		assert.Equal(t, tc.want, got.UTC().Truncate(time.Second).Format(time.RFC3339), tc.in)
	}
}

func TestImmichAutoSyncConfig(t *testing.T) {
	svc, _, _, _ := immichService(t, model.ImmichConfig{URL: "http://x", APIKey: "k", AutoSyncEnabled: true, AutoSyncIntervalMinutes: 15})
	on, every := svc.getAutoSyncConfig()
	assert.True(t, on)
	assert.Equal(t, 15*time.Minute, every)
	assert.False(t, svc.isAutoSyncConfigured(), "nothing selected yet")
	assert.Equal(t, MemoryModeAll, svc.immichMemoryMode())
}
