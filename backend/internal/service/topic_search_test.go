package service

import (
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/imagesource"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// fakeStockAPI answers Unsplash and Pexels searches with total results in
// pages, pointing every photo at its own /img/ path.
func fakeStockAPI(t *testing.T, total int) *httptest.Server {
	t.Helper()
	img := testJPEG(t, 48, 32)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		per, _ := strconv.Atoi(q.Get("per_page"))
		switch r.URL.Path {
		case "/search/photos": // Unsplash
			if r.Header.Get("Authorization") != "Client-ID uk" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprintf(w, `{"total":%d,"results":[`, total)
			for i := (page - 1) * per; i < min(page*per, total); i++ {
				if i > (page-1)*per {
					w.Write([]byte(","))
				}
				fmt.Fprintf(w, `{"id":"u%d","width":48,"height":32,"urls":{"raw":"%s/img/u%d?ixid=1"},"user":{"name":"Ann"}}`, i, srv.URL, i)
			}
			w.Write([]byte(`]}`))
		case "/v1/search": // Pexels
			if r.Header.Get("Authorization") != "pk" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprintf(w, `{"total_results":%d,"photos":[`, total)
			for i := (page - 1) * per; i < min(page*per, total); i++ {
				if i > (page-1)*per {
					w.Write([]byte(","))
				}
				fmt.Fprintf(w, `{"id":%d,"width":48,"height":32,"photographer":"Bo","src":{"large2x":"%s/img/p%d"}}`, i, srv.URL, i)
			}
			w.Write([]byte(`]}`))
		default:
			w.Write(img)
		}
	}))
	t.Cleanup(srv.Close)
	fakeHosts(t, map[string]*httptest.Server{"api.unsplash.com": srv, "api.pexels.com": srv})
	return srv
}

func TestStockSearchesMapResults(t *testing.T) {
	srv := fakeStockAPI(t, 3)

	assets, err := unsplashSearch("uk", false, "lake", 10)
	require.NoError(t, err)
	require.Len(t, assets, 3)
	assert.Equal(t, RemoteAsset{
		ExternalID: "u0", FilePath: srv.URL + "/img/u0?ixid=1&w=1920&q=80&fm=jpg&fit=max",
		Caption: "Photo by Ann on Unsplash", Width: 48, Height: 32,
	}, assets[0])

	assets, err = pexelsSearch("pk", false, "lake", 2)
	require.NoError(t, err)
	require.Len(t, assets, 2, "stops at the limit")
	assert.Equal(t, RemoteAsset{ExternalID: "0", FilePath: srv.URL + "/img/p0", Caption: "Photo by Bo on Pexels", Width: 48, Height: 32}, assets[0])

	_, err = unsplashSearch("wrong", false, "lake", 10)
	assert.ErrorContains(t, err, "status 401")
	_, err = pexelsSearch("wrong", true, "lake", 10)
	assert.ErrorContains(t, err, "status 401")
}

func TestTopicSourceSyncsAndServesPhotos(t *testing.T) {
	fakeStockAPI(t, 2)
	db := setupGoogleDB(t)
	m := newTopicManager(t, db)
	conn := mkConnection(t, db, model.SourcePexels, "Stock", model.TopicConfig{APIKey: "pk", AutoSyncEnabled: true, AutoSyncIntervalMinutes: 30})
	svc := topicOf(t, m, conn)
	assert.Equal(t, model.SourcePexels, svc.Source())
	assert.Equal(t, conn.ID, svc.ConnectionID())
	remote, err := svc.ListRemoteAlbums()
	require.NoError(t, err)
	assert.Empty(t, remote)

	require.NoError(t, svc.TestConnection())
	assert.False(t, svc.isAutoSyncConfigured(), "no topics yet")
	require.NoError(t, svc.SetSyncTopics([]string{"forest"}))
	assert.True(t, svc.isAutoSyncConfigured())
	on, every := svc.getAutoSyncConfig()
	assert.True(t, on)
	assert.Equal(t, 30*time.Minute, every)

	require.NoError(t, svc.ClearAndResync())
	deadline := time.Now().Add(5 * time.Second)
	for {
		n, err := svc.GetPhotoCount()
		require.NoError(t, err)
		if n == 2 && !svc.IsSyncing() {
			break
		}
		require.True(t, time.Now().Before(deadline), "sync did not finish")
		time.Sleep(10 * time.Millisecond)
	}
	assert.Empty(t, svc.LastSyncError())

	plugin := NewTopicSourcePlugin(db, model.SourcePexels)
	assert.Equal(t, model.SourcePexels, plugin.Name())
	dev := model.Device{Name: "F", Width: 48, Height: 32, Source: model.SourcePexels}
	require.NoError(t, db.Create(&dev).Error)
	resp, err := plugin.Fetch(&imagesource.Request{Device: &dev, Source: dev.Source, Width: 48, Height: 32, NativeWidth: 48, NativeHeight: 32})
	require.NoError(t, err)
	assert.Equal(t, image.Rect(0, 0, 48, 32), resp.Image.Bounds())

	require.NoError(t, svc.ClearPhotos())
	n, _ := svc.GetPhotoCount()
	assert.Zero(t, n)
}

func TestTopicSourceNeedsAnAPIKey(t *testing.T) {
	fakeStockAPI(t, 1)
	db := setupGoogleDB(t)
	m := newTopicManager(t, db)
	conn := mkConnection(t, db, model.SourceUnsplash, "Stock", model.TopicConfig{})
	svc := topicOf(t, m, conn)
	assert.Error(t, svc.TestConnection())
	_, err := svc.FetchAlbumAssets(model.Album{ExternalID: "x"})
	assert.ErrorContains(t, err, "api key not configured")
}

func TestURLProxySourcePicksTheFramesURL(t *testing.T) {
	img := testJPEG(t, 20, 10)
	var mu sync.Mutex
	hits := map[string]int{}
	count := func(p string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[p]
	}
	cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path == "/broken" {
			w.Write([]byte("not an image"))
			return
		}
		w.Write(img)
	}))
	defer cam.Close()
	db := setupGoogleDB(t)
	require.NoError(t, db.AutoMigrate(&model.URLSource{}, &model.DeviceURLMapping{}))
	src := NewURLProxySource(db)
	assert.Equal(t, model.SourceURLProxy, src.Name())

	_, err := src.Fetch(&imagesource.Request{})
	assert.Error(t, err, "nothing configured")

	mine := model.URLSource{URL: cam.URL + "/mine"}
	other := model.URLSource{URL: cam.URL + "/other"}
	require.NoError(t, db.Create(&mine).Error)
	require.NoError(t, db.Create(&other).Error)
	dev := model.Device{Name: "F"}
	otherDev := model.Device{Name: "G"}
	require.NoError(t, db.Create(&dev).Error)
	require.NoError(t, db.Create(&otherDev).Error)
	require.NoError(t, db.Create(&model.DeviceURLMapping{DeviceID: dev.ID, URLSourceID: mine.ID}).Error)
	require.NoError(t, db.Create(&model.DeviceURLMapping{DeviceID: otherDev.ID, URLSourceID: other.ID}).Error)

	for i := 0; i < 5; i++ {
		resp, err := src.Fetch(&imagesource.Request{Device: &dev})
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 20, 10), resp.Image.Bounds())
	}
	assert.Equal(t, 5, count("/mine"))
	assert.Zero(t, count("/other"), "another frame's URL is never used")

	broken := model.URLSource{URL: cam.URL + "/broken"}
	require.NoError(t, db.Create(&broken).Error)
	_, err = src.Fetch(&imagesource.Request{})
	assert.ErrorContains(t, err, "decode")

	require.NoError(t, db.Model(&broken).Update("url", "http://127.0.0.1:1/x").Error)
	_, err = src.Fetch(&imagesource.Request{})
	assert.ErrorContains(t, err, "fetch")
}
