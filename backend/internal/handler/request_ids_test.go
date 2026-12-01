package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// The served-thumbnail route needs no login, and built its path from the URL:
// "x/../../<dir>/<name>" read any .jpg on the host.
func TestServedThumbnailRefusesAnythingButItsOwnIDs(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "secret"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "secret", "x.jpg"), []byte("SECRET"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "thumb_1796123456789012345.jpg"), []byte("THUMB"), 0o644))

	e := echo.New()
	h := NewImageHandler(ImageHandlerDeps{DataDir: dataDir})
	e.GET("/served-image-thumbnail/:id", h.GetServedImageThumbnail)

	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path = path // as sent, unnormalized
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	rec := get("/served-image-thumbnail/1796123456789012345")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "THUMB", rec.Body.String())

	for _, id := range []string{"x/../../secret/x", "..", "1/../../secret/x", "12a", ""} {
		rec := get("/served-image-thumbnail/" + id)
		assert.NotEqual(t, http.StatusOK, rec.Code, id)
		assert.NotContains(t, rec.Body.String(), "SECRET", id)
	}
}

// GORM reads a string condition as SQL: an id of "1=1" deleted every URL
// source. The gallery routes now take numeric ids only.
func TestGalleryIDsMustBeNumbers(t *testing.T) {
	n := handlerFrameDBCounter.Add(1)
	db, err := gorm.Open(sqlite.Open(
		fmt.Sprintf("file:handler_ids_test_%d?mode=memory&cache=shared", n)), &gorm.Config{})
	require.NoError(t, err)
	serialiseTestDB(t, db)
	require.NoError(t, db.AutoMigrate(&model.URLSource{}, &model.Image{}))
	require.NoError(t, db.Create(&model.URLSource{URL: "http://a"}).Error)
	require.NoError(t, db.Create(&model.URLSource{URL: "http://b"}).Error)
	require.NoError(t, db.Create(&model.Image{FilePath: "/x.jpg"}).Error)

	h := NewGalleryHandler(db, nil, t.TempDir())
	call := func(method string, fn echo.HandlerFunc, id string) int {
		e := echo.New()
		req := httptest.NewRequest(method, "/", nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("id")
		c.SetParamValues(id)
		_ = fn(c)
		return rec.Code
	}

	for _, id := range []string{"1=1", "1 OR 1=1", "id > 0", "abc"} {
		assert.Equal(t, http.StatusBadRequest, call(http.MethodDelete, h.DeleteURLSource, id), id)
		assert.Equal(t, http.StatusBadRequest, call(http.MethodPut, h.UpdateURLSource, id), id)
		assert.Equal(t, http.StatusBadRequest, call(http.MethodDelete, h.DeletePhoto, id), id)
	}
	var sources, images int64
	db.Model(&model.URLSource{}).Count(&sources)
	db.Model(&model.Image{}).Count(&images)
	assert.EqualValues(t, 2, sources)
	assert.EqualValues(t, 1, images)

	assert.Equal(t, http.StatusOK, call(http.MethodDelete, h.DeleteURLSource, "1"))
	db.Model(&model.URLSource{}).Count(&sources)
	assert.EqualValues(t, 1, sources)
}

// Push used to take a server path too and send whatever file it named to the
// device -- any host registered as one. It takes a gallery image id only.
func TestPushTakesOnlyAGalleryImage(t *testing.T) {
	h := NewDeviceHandler(nil, nil, nil)
	for name, body := range map[string]string{
		"path only":  `{"url":"/etc/passwd"}`,
		"no image":   `{}`,
		"zero image": `{"image_id":0,"url":"/data/photoframe.db"}`,
	} {
		e := echo.New()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("id")
		c.SetParamValues("1")
		_ = h.PushToDevice(c)
		assert.Equal(t, http.StatusBadRequest, rec.Code, name)
	}
}
