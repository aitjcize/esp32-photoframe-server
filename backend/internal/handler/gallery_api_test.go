package handler

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

func TestUploadPhotoStoresFileAndDimensions(t *testing.T) {
	a := newTestApp(t)
	rec := a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "portrait.png", gradientPNG(t, 30, 50), map[string]string{"caption": "kids"}))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	got := decodeJSON[map[string]any](t, rec)
	assert.Equal(t, "kids", got["caption"])
	assert.Equal(t, float64(30), got["width"])
	assert.Equal(t, float64(50), got["height"])
	assert.Equal(t, "portrait", got["orientation"])
	assert.Equal(t, model.SourceGallery, got["source"])
	assert.Nil(t, got["album_id"])
	assert.Equal(t, fmt.Sprintf("api/gallery/thumbnail/%v", got["id"]), got["thumbnail_url"])

	var img model.Image
	require.NoError(t, a.db.First(&img, uint(got["id"].(float64))).Error)
	assert.Equal(t, filepath.Join(a.dataDir, "photos", "gallery"), filepath.Dir(img.FilePath))
	assert.Equal(t, ".png", filepath.Ext(img.FilePath))
	_, err := os.Stat(img.FilePath)
	assert.NoError(t, err)
}

func TestUploadPhotoRejectsBadInput(t *testing.T) {
	a := newTestApp(t)
	cases := []struct {
		name     string
		body     multipartBody
		wantCode int
		wantMsg  string
	}{
		{"no file", upload(t, "", nil, map[string]string{"caption": "x"}), http.StatusBadRequest, "file is required"},
		{"not an image", upload(t, "notes.txt", []byte("hello"), nil), http.StatusBadRequest, "not a supported image"},
		{"bad album id", upload(t, "a.png", gradientPNG(t, 4, 4), map[string]string{"album_id": "abc"}), http.StatusBadRequest, "invalid album_id"},
		{"negative album id", upload(t, "a.png", gradientPNG(t, 4, 4), map[string]string{"album_id": "-3"}), http.StatusBadRequest, "invalid album_id"},
		{"unknown album", upload(t, "a.png", gradientPNG(t, 4, 4), map[string]string{"album_id": "999"}), http.StatusNotFound, "gallery album not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := a.admin(http.MethodPost, "/api/gallery/upload", tc.body)
			assert.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), tc.wantMsg)
		})
	}
	var n int64
	a.db.Model(&model.Image{}).Count(&n)
	assert.Zero(t, n, "nothing is stored")
	entries, _ := os.ReadDir(filepath.Join(a.dataDir, "photos", "gallery"))
	assert.Empty(t, entries, "rejected files are removed")
}

// By date taken, across UTC offsets, and by date added without one.
func TestGalleryNewestFirst(t *testing.T) {
	a := newTestApp(t)
	albums := []model.Album{{Name: "Old", ExternalID: "Old", Source: model.SourceGallery}, {Name: "New", ExternalID: "New", Source: model.SourceGallery}, {Name: "Empty", ExternalID: "Empty", Source: model.SourceGallery}}
	require.NoError(t, a.db.Create(&albums).Error)
	at := func(s string) *time.Time {
		v, err := time.Parse(time.RFC3339, s)
		require.NoError(t, err)
		return &v
	}
	photos := []model.Image{
		{Caption: "2020", PhotoTakenAt: at("2020-05-01T10:00:00Z"), CreatedAt: *at("2026-03-01T00:00:00Z")},
		{Caption: "2024 later", PhotoTakenAt: at("2024-05-01T10:00:00Z"), CreatedAt: *at("2026-01-01T00:00:00Z")},
		{Caption: "2024 earlier", PhotoTakenAt: at("2024-05-01T12:00:00+08:00"), CreatedAt: *at("2026-02-01T00:00:00Z")},
		{Caption: "undated", CreatedAt: *at("2022-01-01T00:00:00Z")},
	}
	for i := range photos {
		photos[i].Source = model.SourceGallery
	}
	require.NoError(t, a.db.Create(&photos).Error)
	for i, album := range []int{0, 1, 1, 0} {
		require.NoError(t, a.db.Create(&model.ImageAlbumMembership{ImageID: photos[i].ID, AlbumID: albums[album].ID}).Error)
	}

	captions := func(query string) []string {
		rec := a.admin(http.MethodGet, "/api/gallery/photos"+query, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out []string
		for _, p := range decodeJSON[struct {
			Photos []struct{ Caption string }
		}](t, rec).Photos {
			out = append(out, p.Caption)
		}
		return out
	}
	assert.Equal(t, []string{"2024 later", "2024 earlier", "undated", "2020"}, captions(""))
	assert.Equal(t, []string{"undated", "2020"}, captions("?limit=2&offset=2"))
	assert.Equal(t, []string{"undated", "2020"}, captions(fmt.Sprintf("?album=%d", albums[0].ID)))
	// Several albums are listed together, a photo in both of them once
	require.NoError(t, a.db.Create(&model.ImageAlbumMembership{ImageID: photos[0].ID, AlbumID: albums[1].ID}).Error)
	assert.Equal(t, []string{"2024 later", "2024 earlier", "undated", "2020"},
		captions(fmt.Sprintf("?album=%d,%d", albums[0].ID, albums[1].ID)))
	for _, bad := range []string{"x", "1,x", "1,"} {
		assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, "/api/gallery/photos?album="+bad, nil).Code, bad)
	}

	newest := map[string]*time.Time{}
	for _, album := range decodeJSON[[]model.Album](t, a.admin(http.MethodGet, "/api/albums", nil)) {
		newest[album.Name] = album.NewestPhotoAt
	}
	assert.Nil(t, newest["Empty"])
	require.NotNil(t, newest["Old"])
	assert.WithinDuration(t, photos[3].CreatedAt, *newest["Old"], time.Second)
	assert.WithinDuration(t, *photos[1].PhotoTakenAt, *newest["New"], time.Second)
}

func TestGalleryAlbumsLifecycle(t *testing.T) {
	a := newTestApp(t)

	rec := a.admin(http.MethodPost, "/api/gallery/albums", map[string]string{"name": "Trips"})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	album := decodeJSON[model.Album](t, rec)
	assert.Equal(t, "Trips", album.Name)
	assert.Equal(t, model.SourceGallery, album.Source)

	rec = a.admin(http.MethodPost, "/api/gallery/albums", map[string]string{"name": "  "})
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a blank name is refused")

	// Upload straight into the album, and file another photo afterwards.
	rec = a.admin(http.MethodPost, "/api/gallery/upload", upload(t, "a.png", gradientPNG(t, 8, 4), map[string]string{"album_id": fmt.Sprint(album.ID)}))
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, float64(album.ID), decodeJSON[map[string]any](t, rec)["album_id"])
	loose := a.uploadPhoto(8, 4)
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/gallery/photos/%d/album", loose), map[string]any{"album_id": album.ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/photos?album=%d", album.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, float64(2), decodeJSON[map[string]any](t, rec)["total"])

	rec = a.admin(http.MethodGet, "/api/albums?source=gallery", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	albums := decodeJSON[[]model.Album](t, rec)
	require.Len(t, albums, 1)
	assert.Equal(t, 2, albums[0].AssetCount)

	// Unfile one (album_id 0 means none).
	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/gallery/photos/%d/album", loose), map[string]any{"album_id": 0})
	require.Equal(t, http.StatusOK, rec.Code)
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/photos?album=%d", album.ID), nil)
	assert.Equal(t, float64(1), decodeJSON[map[string]any](t, rec)["total"])

	rec = a.admin(http.MethodPut, fmt.Sprintf("/api/gallery/albums/%d", album.ID), map[string]string{"name": "Holidays"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "Holidays", decodeJSON[model.Album](t, rec).Name)

	for _, tc := range []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodPut, "/api/gallery/albums/abc", map[string]string{"name": "x"}, http.StatusBadRequest},
		{http.MethodPut, "/api/gallery/albums/999", map[string]string{"name": "x"}, http.StatusNotFound},
		{http.MethodDelete, "/api/gallery/albums/0", nil, http.StatusBadRequest},
		{http.MethodDelete, "/api/gallery/albums/999", nil, http.StatusNotFound},
		{http.MethodPut, "/api/gallery/photos/x/album", map[string]any{"album_id": 1}, http.StatusBadRequest},
		{http.MethodPut, fmt.Sprintf("/api/gallery/photos/%d/album", loose), map[string]any{"album_id": 999}, http.StatusNotFound},
	} {
		assert.Equal(t, tc.want, a.admin(tc.method, tc.path, tc.body).Code, "%s %s", tc.method, tc.path)
	}

	// Deleting with ?photos=true takes the album's photos and files along.
	var member model.Image
	require.NoError(t, a.db.Where("id <> ?", loose).First(&member).Error)
	rec = a.admin(http.MethodDelete, fmt.Sprintf("/api/gallery/albums/%d?photos=true", album.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, float64(1), decodeJSON[map[string]any](t, rec)["photos_deleted"])
	_, err := os.Stat(member.FilePath)
	assert.True(t, os.IsNotExist(err), "the album photo's file is removed")
	var n int64
	a.db.Model(&model.Image{}).Count(&n)
	assert.EqualValues(t, 1, n, "the unfiled photo stays")
}

func TestListPhotosFiltersAndPaginates(t *testing.T) {
	a := newTestApp(t)
	conn := model.Connection{Source: model.SourceImmich, Name: "Home", Enabled: true}
	require.NoError(t, a.db.Create(&conn).Error)
	for i := 0; i < 3; i++ {
		a.uploadPhoto(8, 6)
	}
	require.NoError(t, a.db.Create(&model.Image{Source: model.SourceImmich, ExternalID: "x1", ConnectionID: &conn.ID}).Error)

	list := func(q string) map[string]any {
		rec := a.admin(http.MethodGet, "/api/gallery/photos"+q, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decodeJSON[map[string]any](t, rec)
	}
	all := list("")
	assert.Equal(t, float64(4), all["total"])
	assert.Equal(t, float64(50), all["limit"])

	page := list("?source=gallery&limit=2&offset=1")
	assert.Equal(t, float64(3), page["total"])
	assert.Len(t, page["photos"], 2)
	assert.Equal(t, float64(1), page["offset"])

	byConn := list(fmt.Sprintf("?connection_id=%d", conn.ID))
	assert.Equal(t, float64(1), byConn["total"])
	photo := byConn["photos"].([]any)[0].(map[string]any)
	assert.Equal(t, model.SourceImmich, photo["source"])

	// Nonsense paging falls back to the defaults.
	bad := list("?limit=-1&offset=-5")
	assert.Equal(t, float64(50), bad["limit"])
	assert.Equal(t, float64(0), bad["offset"])

	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodGet, "/api/gallery/photos?connection_id=x", nil).Code)
}

func TestGalleryThumbnailIsGeneratedAndCached(t *testing.T) {
	a := newTestApp(t)
	id := a.uploadPhoto(800, 400)

	rec := a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", id), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "public, max-age=86400", rec.Header().Get("Cache-Control"))
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	require.NoError(t, err)
	// Fits 400x240 keeping the 2:1 aspect.
	assert.Equal(t, 400, cfg.Width)
	assert.Equal(t, 200, cfg.Height)

	thumb := filepath.Join(a.dataDir, "thumbnails", fmt.Sprintf("%d.jpg", id))
	_, err = os.Stat(thumb)
	require.NoError(t, err, "the thumbnail is cached on disk")

	// The cache is served even after the original is gone.
	var img model.Image
	require.NoError(t, a.db.First(&img, id).Error)
	require.NoError(t, os.Remove(img.FilePath))
	assert.Equal(t, http.StatusOK, a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", id), nil).Code)

	require.NoError(t, os.Remove(thumb))
	rec = a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", id), nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, rec.Body.String(), "source file missing")
}

func jpegWidth(t *testing.T, data []byte) int {
	t.Helper()
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	return cfg.Width
}

// For looking at one photo by itself. The grid's stays small.
func TestGalleryThumbnailInLarge(t *testing.T) {
	a := newTestApp(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(jpegBytes(t, 2560, 1280))
	}))
	defer remote.Close()
	pexels := model.Image{Source: model.SourcePexels, FilePath: remote.URL + "/p.jpg"}
	require.NoError(t, a.db.Create(&pexels).Error)

	for _, c := range []struct{ id, small, large any }{
		{a.uploadPhoto(2560, 1280), 400, 1280},
		{pexels.ID, 400, 1280},
		{a.uploadPhoto(800, 400), 400, 800}, // No larger than it is
	} {
		path := fmt.Sprintf("/api/gallery/thumbnail/%v", c.id)
		// Whichever is asked for first
		for _, ask := range []struct {
			query string
			width any
		}{{"?size=large", c.large}, {"", c.small}, {"?size=large", c.large}, {"", c.small}} {
			rec := a.admin(http.MethodGet, path+ask.query, nil)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Equal(t, ask.width, jpegWidth(t, rec.Body.Bytes()), ask.query)
			assert.Contains(t, rec.Header().Get("Cache-Control"), "max-age")
		}
	}
}

func TestGalleryThumbnailErrors(t *testing.T) {
	a := newTestApp(t)
	noPath := model.Image{Source: model.SourceGallery}
	require.NoError(t, a.db.Create(&noPath).Error)
	corrupt := filepath.Join(a.dataDir, "corrupt.jpg")
	require.NoError(t, os.MkdirAll(a.dataDir, 0o755))
	require.NoError(t, os.WriteFile(corrupt, []byte("not a jpeg"), 0o644))
	bad := model.Image{Source: model.SourceGallery, FilePath: corrupt}
	require.NoError(t, a.db.Create(&bad).Error)

	cases := []struct {
		path string
		want int
	}{
		{"/api/gallery/thumbnail/abc", http.StatusBadRequest},
		{"/api/gallery/thumbnail/999", http.StatusNotFound},
		{fmt.Sprintf("/api/gallery/thumbnail/%d", noPath.ID), http.StatusNotFound},
		{fmt.Sprintf("/api/gallery/thumbnail/%d", bad.ID), http.StatusInternalServerError},
		{fmt.Sprintf("/api/gallery/thumbnail/%d?size=large", bad.ID), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, a.admin(http.MethodGet, tc.path, nil).Code, tc.path)
	}
}

func TestRemotePhotoThumbnailIsFetchedOnceThenCached(t *testing.T) {
	a := newTestApp(t)
	hits := 0
	var jpg bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 300, 600)), nil))
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/gone.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Write(jpg.Bytes())
	}))
	defer remote.Close()

	img := model.Image{Source: model.SourceUnsplash, FilePath: remote.URL + "/photo.jpg"}
	require.NoError(t, a.db.Create(&img).Error)
	for i := 0; i < 2; i++ {
		rec := a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", img.ID), nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		require.NoError(t, err)
		assert.Equal(t, 120, cfg.Width)
		assert.Equal(t, 240, cfg.Height)
	}
	assert.Equal(t, 1, hits, "the second request is served from the cache")

	gone := model.Image{Source: model.SourcePexels, FilePath: remote.URL + "/gone.jpg"}
	require.NoError(t, a.db.Create(&gone).Error)
	assert.Equal(t, http.StatusBadGateway, a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", gone.ID), nil).Code)
}

func TestDeletePhotoRemovesRowFileAndThumbnail(t *testing.T) {
	a := newTestApp(t)
	id := a.uploadPhoto(40, 20)
	require.Equal(t, http.StatusOK, a.admin(http.MethodGet, fmt.Sprintf("/api/gallery/thumbnail/%d", id), nil).Code)
	var img model.Image
	require.NoError(t, a.db.First(&img, id).Error)

	rec := a.admin(http.MethodDelete, fmt.Sprintf("/api/gallery/photos/%d", id), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var n int64
	a.db.Unscoped().Model(&model.Image{}).Where("id = ?", id).Count(&n)
	assert.Zero(t, n, "hard deleted")
	_, err := os.Stat(img.FilePath)
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(a.dataDir, "thumbnails", fmt.Sprintf("%d.jpg", id)))
	assert.True(t, os.IsNotExist(err))

	assert.Equal(t, http.StatusNotFound, a.admin(http.MethodDelete, fmt.Sprintf("/api/gallery/photos/%d", id), nil).Code)
	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodDelete, "/api/gallery/photos/1=1", nil).Code)
}

func TestSelectedPhotosMoveAndDeleteTogether(t *testing.T) {
	a := newTestApp(t)
	album := decodeJSON[model.Album](t, a.admin(http.MethodPost, "/api/gallery/albums", map[string]string{"name": "Trips"}))
	other := decodeJSON[model.Album](t, a.admin(http.MethodPost, "/api/gallery/albums", map[string]string{"name": "Old"}))
	one, two, three := a.uploadPhoto(8, 4), a.uploadPhoto(8, 4), a.uploadPhoto(8, 4)
	synced := model.Image{Source: model.SourceUnsplash, FilePath: "https://example.com/a.jpg"}
	require.NoError(t, a.db.Create(&synced).Error)
	in := func(album uint) (ids []uint) {
		a.db.Model(&model.ImageAlbumMembership{}).Where("album_id = ?", album).Order("image_id").Pluck("image_id", &ids)
		return ids
	}
	move := func(album any, ids ...uint) int {
		return a.admin(http.MethodPut, "/api/gallery/photos/album", map[string]any{"ids": ids, "album_id": album}).Code
	}
	remove := func(ids ...uint) *httptest.ResponseRecorder {
		return a.admin(http.MethodPost, "/api/gallery/photos/delete", map[string]any{"ids": ids})
	}

	require.Equal(t, http.StatusOK, move(other.ID, one))
	require.Equal(t, http.StatusOK, move(album.ID, two, one, two))
	assert.Equal(t, []uint{one, two}, in(album.ID))
	assert.Empty(t, in(other.ID), "a photo is in one album")

	// One that can't be moved: none are.
	assert.Equal(t, http.StatusBadRequest, move(other.ID, one, 9999))
	assert.Equal(t, http.StatusBadRequest, move(other.ID, one, synced.ID))
	assert.Equal(t, http.StatusNotFound, move(9999, one))
	assert.Equal(t, http.StatusBadRequest, move(other.ID))
	assert.Equal(t, []uint{one, two}, in(album.ID))

	require.Equal(t, http.StatusOK, move(nil, one))
	assert.Equal(t, []uint{two}, in(album.ID))

	assert.Equal(t, http.StatusBadRequest, remove().Code)
	assert.Equal(t, http.StatusBadRequest, remove(0, one).Code)
	many := make([]uint, 5001)
	for i := range many {
		many[i] = uint(i + 1)
	}
	assert.Equal(t, http.StatusBadRequest, remove(many...).Code)

	var img model.Image
	require.NoError(t, a.db.First(&img, two).Error)
	rec := remove(two, synced.ID, 9999)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, float64(2), decodeJSON[map[string]any](t, rec)["count"])
	assert.NoFileExists(t, img.FilePath)
	var left []uint
	a.db.Unscoped().Model(&model.Image{}).Order("id").Pluck("id", &left)
	assert.Equal(t, []uint{one, three}, left)
	assert.Empty(t, in(album.ID))
}

func TestDeletePhotosByFilter(t *testing.T) {
	a := newTestApp(t)
	conn := model.Connection{Source: model.SourceImmich, Name: "Home", Enabled: true}
	require.NoError(t, a.db.Create(&conn).Error)
	album := model.Album{Source: model.SourceImmich, ExternalID: "al", ConnectionID: &conn.ID, Name: "A", SyncEnabled: true}
	require.NoError(t, a.db.Create(&album).Error)
	require.NoError(t, a.db.Create(&model.Image{Source: model.SourceImmich, ExternalID: "1", ConnectionID: &conn.ID}).Error)
	require.NoError(t, a.db.Create(&model.Image{Source: model.SourceImmich, ExternalID: "2", ConnectionID: &conn.ID}).Error)
	galleryID := a.uploadPhoto(10, 10)

	assert.Equal(t, http.StatusBadRequest, a.admin(http.MethodDelete, "/api/gallery/photos?connection_id=0", nil).Code)

	rec := a.admin(http.MethodDelete, fmt.Sprintf("/api/gallery/photos?connection_id=%d", conn.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decodeJSON[map[string]any](t, rec)
	assert.Equal(t, float64(2), got["count"])
	assert.Equal(t, "Deleted 2 photos", got["message"])

	require.NoError(t, a.db.First(&album, album.ID).Error)
	assert.False(t, album.SyncEnabled, "the connection's albums stop syncing so they are not re-imported")
	var left []model.Image
	require.NoError(t, a.db.Find(&left).Error)
	require.Len(t, left, 1)
	assert.Equal(t, galleryID, left[0].ID)

	rec = a.admin(http.MethodDelete, "/api/gallery/photos?source=gallery", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	_, err := os.Stat(left[0].FilePath)
	assert.True(t, os.IsNotExist(err))
}
