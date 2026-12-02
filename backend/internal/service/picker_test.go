package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// fakePicker is the Google Photos Picker API plus the CDN its baseUrls point
// at. items are served in pages of pageSize.
type fakePicker struct {
	srv      *httptest.Server
	mu       sync.Mutex
	items    []map[string]any
	pageSize int
	mediaSet bool
	listFail bool
	auth     []string
	photo    []byte
}

func newFakePicker(t *testing.T) *fakePicker {
	t.Helper()
	f := &fakePicker{pageSize: 100, photo: testJPEG(t, 60, 90)}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
			w.Write([]byte(`{"id":"sess-1","pickerUri":"https://photos.google.com/picker/sess-1"}`))
		case r.URL.Path == "/v1/sessions/sess-1":
			fmt.Fprintf(w, `{"id":"sess-1","mediaItemsSet":%v}`, f.mediaSet)
		case r.URL.Path == "/v1/mediaItems":
			if f.listFail {
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte("picker denied"))
				return
			}
			assert.Equal(t, "sess-1", r.URL.Query().Get("sessionId"))
			start := 0
			if tok := r.URL.Query().Get("pageToken"); tok != "" {
				fmt.Sscanf(tok, "p%d", &start)
			}
			end := min(start+f.pageSize, len(f.items))
			resp := map[string]any{"mediaItems": f.items[start:end]}
			if end < len(f.items) {
				resp["nextPageToken"] = fmt.Sprintf("p%d", end)
			}
			json.NewEncoder(w).Encode(resp)
		case strings.HasPrefix(r.URL.Path, "/cdn/"):
			if strings.Contains(r.URL.Path, "broken") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			assert.True(t, strings.HasSuffix(r.URL.Path, "=w1600-h1600"), r.URL.Path)
			w.Write(f.photo)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	fakeHosts(t, map[string]*httptest.Server{
		"photospicker.googleapis.com": f.srv,
		"lh3.googleusercontent.com":   f.srv,
	})
	return f
}

func pickedItem(id, mime, baseURL string) map[string]any {
	return map[string]any{"id": id, "mediaFile": map[string]any{"baseUrl": baseURL, "mimeType": mime, "filename": id + ".jpg"}}
}

// signedInGoogle returns a Google Photos service whose stored token is valid,
// so no refresh happens.
func signedInGoogle(t *testing.T) (*GooglePhotosService, *gorm.DB, model.Connection) {
	t.Helper()
	db := setupGoogleDB(t)
	m := newGoogleManager(t, db, staticGoogleConfig{id: "cid", secret: "cs"})
	conn := mkConnection(t, db, model.SourceGooglePhotos, "Me", struct{}{})
	st, _ := json.Marshal(model.GoogleState{AccessToken: "live-token", Expiry: time.Now().Add(time.Hour)})
	require.NoError(t, db.Model(&model.Connection{}).Where("id = ?", conn.ID).Update("state", string(st)).Error)
	svc, err := m.Google(conn.ID)
	require.NoError(t, err)
	return svc, db, conn
}

func TestPickerSessionCreateAndPoll(t *testing.T) {
	f := newFakePicker(t)
	svc, _, _ := signedInGoogle(t)

	id, uri, err := svc.CreatePickerSession()
	require.NoError(t, err)
	assert.Equal(t, "sess-1", id)
	assert.Equal(t, "https://photos.google.com/picker/sess-1", uri)

	done, err := svc.PollPickerSession("sess-1")
	require.NoError(t, err)
	assert.False(t, done)
	f.mediaSet = true
	done, err = svc.PollPickerSession("sess-1")
	require.NoError(t, err)
	assert.True(t, done)

	_, err = svc.PollPickerSession("other")
	assert.ErrorContains(t, err, "status 404")
	for _, a := range f.auth {
		assert.Equal(t, "Bearer live-token", a)
	}
}

func TestPickerImportsPickedPhotosAcrossPages(t *testing.T) {
	f := newFakePicker(t)
	f.pageSize = 2
	cdn := "https://lh3.googleusercontent.com/cdn/"
	f.items = []map[string]any{
		pickedItem("p1", "image/jpeg", cdn+"p1"),
		pickedItem("v1", "video/mp4", cdn+"v1"),
		pickedItem("nobase", "image/jpeg", ""),
		pickedItem("bad", "image/jpeg", cdn+"broken"),
		pickedItem("p2", "image/heic", cdn+"p2"),
	}
	svc, db, conn := signedInGoogle(t)

	n, err := svc.ProcessPickerSession("sess-1")
	require.NoError(t, err)
	assert.Equal(t, 2, n, "two photos imported; the video, the empty item and the failed download are skipped")

	p := svc.PickerProgress("sess-1")
	require.NotNil(t, p)
	assert.Equal(t, PickerProgress{Total: 5, Processed: 5, Status: "done"}, *p)

	var imgs []model.Image
	require.NoError(t, db.Order("id").Find(&imgs).Error)
	require.Len(t, imgs, 2)
	for _, img := range imgs {
		assert.Equal(t, model.SourceGooglePhotos, img.Source)
		require.NotNil(t, img.ConnectionID)
		assert.Equal(t, conn.ID, *img.ConnectionID)
		assert.Equal(t, 60, img.Width)
		assert.Equal(t, 90, img.Height)
		assert.Equal(t, "portrait", img.Orientation)
		_, err := os.Stat(img.FilePath)
		assert.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("%d_", conn.ID), filepath.Base(img.FilePath)[:len(fmt.Sprint(conn.ID))+1])
	}
	count, err := svc.GetPhotoCount()
	require.NoError(t, err)
	assert.EqualValues(t, 2, count)

	// Picking the same photos again imports nothing new.
	n, err = svc.ProcessPickerSession("sess-1")
	require.NoError(t, err)
	assert.Zero(t, n)

	// A photo whose file went missing is fetched again.
	require.NoError(t, os.Remove(imgs[0].FilePath))
	n, err = svc.ProcessPickerSession("sess-1")
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	// Clearing removes rows and files.
	require.NoError(t, svc.ClearPhotos())
	count, _ = svc.GetPhotoCount()
	assert.Zero(t, count)
	_, err = os.Stat(imgs[1].FilePath)
	assert.True(t, os.IsNotExist(err))
}

func TestPickerListFailureIsRecordedInProgress(t *testing.T) {
	f := newFakePicker(t)
	f.listFail = true
	svc, _, _ := signedInGoogle(t)

	_, err := svc.ProcessPickerSession("sess-1")
	assert.ErrorContains(t, err, "picker denied")
	p := svc.PickerProgress("sess-1")
	require.NotNil(t, p)
	assert.Equal(t, "error", p.Status)
	assert.Contains(t, p.Error, "failed to list items")
	assert.Nil(t, svc.PickerProgress("unknown"))
}

func TestPickerNeedsASignedInAccount(t *testing.T) {
	newFakePicker(t)
	db := setupGoogleDB(t)
	m := newGoogleManager(t, db, staticGoogleConfig{id: "cid", secret: "cs"})
	conn := mkConnection(t, db, model.SourceGooglePhotos, "Me", struct{}{})
	svc, err := m.Google(conn.ID)
	require.NoError(t, err)

	_, _, err = svc.CreatePickerSession()
	assert.Error(t, err)
	_, err = svc.PollPickerSession("sess-1")
	assert.Error(t, err)
	_, err = svc.ProcessPickerSession("sess-1")
	assert.Error(t, err)
}

func TestPickerCreateSessionReportsAPIErrors(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte("slow down"))
	}))
	defer api.Close()
	fakeHosts(t, map[string]*httptest.Server{"photospicker.googleapis.com": api})
	svc, _, _ := signedInGoogle(t)
	_, _, err := svc.CreatePickerSession()
	assert.ErrorContains(t, err, "status 429")
	assert.ErrorContains(t, err, "slow down")
}

func TestPickerCancelImportsStopsAnImport(t *testing.T) {
	f := newFakePicker(t)
	cdn := "https://lh3.googleusercontent.com/cdn/"
	for i := 0; i < 3; i++ {
		f.items = append(f.items, pickedItem(fmt.Sprintf("p%d", i), "image/jpeg", cdn+fmt.Sprintf("p%d", i)))
	}
	svc, _, conn := signedInGoogle(t)
	picker := svc.picker

	// A cancelled tracker makes the next item stop the import.
	tracker := picker.beginImport(conn.ID)
	tracker.cancelled.Store(true)
	tracker.cancel()
	_, err := svc.ProcessPickerSession("sess-1")
	picker.endImport(tracker)
	require.Error(t, err)

	// CancelImports with nothing running returns at once.
	picker.CancelImports(999)
	picker.CancelImports(conn.ID)
	p := svc.PickerProgress("sess-1")
	require.NotNil(t, p)
	assert.Equal(t, "error", p.Status)
}

func TestPickerClaimItemIsExclusive(t *testing.T) {
	p := NewPickerService(nil, t.TempDir())
	assert.True(t, p.claimItem("1/a"))
	assert.False(t, p.claimItem("1/a"))
	assert.True(t, p.claimItem("2/a"))
	p.releaseItem("1/a")
	assert.True(t, p.claimItem("1/a"))
}
