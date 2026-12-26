package handler

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/internal/service"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/imageops"
	"github.com/labstack/echo/v4"
	xdraw "golang.org/x/image/draw"
	"gorm.io/gorm"
)

type GalleryHandler struct {
	db      *gorm.DB
	conns   *service.ConnectionManager
	dataDir string
}

func NewGalleryHandler(db *gorm.DB, conns *service.ConnectionManager, dataDir string) *GalleryHandler {
	return &GalleryHandler{
		db:      db,
		conns:   conns,
		dataDir: dataDir,
	}
}

// ListPhotos returns a paginated list of photos, optionally filtered by
// source and by connection.
func (h *GalleryHandler) ListPhotos(c echo.Context) error {
	limit := 50
	offset := 0
	source := c.QueryParam("source")
	connectionID := c.QueryParam("connection_id")

	if limitStr := c.QueryParam("limit"); limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}

	if offsetStr := c.QueryParam("offset"); offsetStr != "" {
		if o, err := strconv.Atoi(offsetStr); err == nil && o >= 0 {
			offset = o
		}
	}

	query := h.db.Model(&model.Image{})
	if source != "" {
		query = query.Where("source = ?", source)
	}
	if connectionID != "" {
		cid, err := strconv.Atoi(connectionID)
		if err != nil {
			return respondError(c, http.StatusBadRequest, "invalid connection_id")
		}
		query = query.Where("connection_id = ?", cid)
	}
	// Optional album filter (internal album row id) — group the gallery by album.
	if albumStr := c.QueryParam("album"); albumStr != "" {
		if aid, err := strconv.Atoi(albumStr); err == nil {
			query = query.
				Joins("JOIN image_album_memberships m ON m.image_id = images.id").
				Where("m.album_id = ?", aid)
		}
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to count photos")
	}

	var items []model.Image
	if err := service.NewestFirst(query).Limit(limit).Offset(offset).Find(&items).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to list photos")
	}

	type PhotoResponse struct {
		ID           uint      `json:"id"`
		ThumbnailURL string    `json:"thumbnail_url"`
		CreatedAt    time.Time `json:"created_at"`
		// Listed by this, or by created_at where it is null
		PhotoTakenAt   *time.Time `json:"photo_taken_at"`
		PhotoDateLocal bool       `json:"photo_date_local"`
		Caption        string     `json:"caption"`
		Width          int        `json:"width"`
		Height         int        `json:"height"`
		Orientation    string     `json:"orientation"`
		Source         string     `json:"source"`
		ConnectionID   *uint      `json:"connection_id"`
	}

	var photos []PhotoResponse
	for _, item := range items {
		photos = append(photos, PhotoResponse{
			ID:             item.ID,
			ThumbnailURL:   fmt.Sprintf("api/gallery/thumbnail/%d", item.ID),
			CreatedAt:      item.CreatedAt,
			PhotoTakenAt:   item.PhotoTakenAt,
			PhotoDateLocal: item.PhotoDateLocal,
			Caption:        item.Caption,
			Width:          item.Width,
			Height:         item.Height,
			Orientation:    item.Orientation,
			Source:         item.Source,
			ConnectionID:   item.ConnectionID,
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"photos": photos,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// UploadPhoto accepts a multipart upload and stores it in the gallery.
// Form fields: file (required), caption (optional), album_id (optional: a
// gallery album to file the photo under). Optional photo_taken_at accepts an
// RFC3339 capture timestamp; photo_date_local preserves camera wall-clock time.
// Omission reads DateTimeOriginal from the original upload; an empty date
// explicitly leaves it unknown. Upload time is never used as a capture date.
func (h *GalleryHandler) UploadPhoto(c echo.Context) error {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		return respondError(c, http.StatusBadRequest, "file is required")
	}
	// An explicitly empty date suppresses EXIF fallback; omission reads EXIF.
	_, dateProvided := c.Request().MultipartForm.Value["photo_taken_at"]
	var photoTakenAt *time.Time
	photoDateLocal := false
	if dateProvided {
		photoTakenAt, err = imageops.ParsePhotoDate(c.FormValue("photo_taken_at"))
		if err != nil {
			return respondError(c, http.StatusBadRequest, err.Error())
		}
		if value := c.FormValue("photo_date_local"); value != "" {
			photoDateLocal, err = strconv.ParseBool(value)
			if err != nil {
				return respondError(c, http.StatusBadRequest, "photo_date_local must be a boolean")
			}
		}
		photoDateLocal = photoTakenAt != nil && photoDateLocal
	}
	var albumID *uint
	if v := strings.TrimSpace(c.FormValue("album_id")); v != "" {
		id, err := strconv.Atoi(v)
		if err != nil || id <= 0 {
			return respondError(c, http.StatusBadRequest, "invalid album_id")
		}
		if _, err := service.GalleryAlbum(h.db, uint(id)); err != nil {
			if errors.Is(err, service.ErrGalleryAlbumNotFound) {
				return respondError(c, http.StatusNotFound, "gallery album not found")
			}
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		u := uint(id)
		albumID = &u
	}

	galleryDir := filepath.Join(h.dataDir, "photos", "gallery")
	if err := os.MkdirAll(galleryDir, 0755); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to create gallery directory")
	}

	src, err := fileHeader.Open()
	if err != nil {
		return respondError(c, http.StatusBadRequest, "failed to open upload")
	}
	defer src.Close()

	destPath := filepath.Join(galleryDir, fmt.Sprintf("upload_%d%s", time.Now().UnixNano(), filepath.Ext(fileHeader.Filename)))
	dst, err := os.Create(destPath)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to write file")
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(destPath)
		return respondError(c, http.StatusInternalServerError, "failed to save file")
	}
	dst.Close()
	if !dateProvided {
		photoTakenAt = imageops.ReadPhotoDate(destPath)
		photoDateLocal = photoTakenAt != nil
	}

	// Bake EXIF orientation into the pixels so iPhone portrait shots
	// (Orientation=6 with landscape pixels) display the right way up.
	// Failure is non-fatal: log and continue with the original file.
	if err := imageops.AutoOrient(destPath); err != nil {
		log.Printf("auto-orient failed for upload %s: %v", destPath, err)
	}

	width, height, orientation := decodeImageDimensions(destPath)
	if width == 0 || height == 0 {
		os.Remove(destPath)
		return respondError(c, http.StatusBadRequest, "uploaded file is not a supported image")
	}

	img := model.Image{
		FilePath:       destPath,
		Source:         model.SourceGallery,
		UserID:         1,
		Status:         "pending",
		CreatedAt:      time.Now(),
		PhotoTakenAt:   photoTakenAt,
		PhotoDateLocal: photoDateLocal,
		Caption:        c.FormValue("caption"),
		Width:          width,
		Height:         height,
		Orientation:    orientation,
	}
	err = h.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&img).Error; e != nil {
			return e
		}
		if albumID == nil {
			return nil
		}
		return tx.Create(&model.ImageAlbumMembership{ImageID: img.ID, AlbumID: *albumID}).Error
	})
	if err != nil {
		os.Remove(destPath)
		return respondError(c, http.StatusInternalServerError, "failed to save photo")
	}

	return c.JSON(http.StatusCreated, map[string]interface{}{
		"id":               img.ID,
		"caption":          img.Caption,
		"width":            img.Width,
		"height":           img.Height,
		"orientation":      img.Orientation,
		"source":           img.Source,
		"album_id":         albumID,
		"created_at":       img.CreatedAt,
		"photo_taken_at":   img.PhotoTakenAt,
		"photo_date_local": img.PhotoDateLocal,
		"thumbnail_url":    fmt.Sprintf("api/gallery/thumbnail/%d", img.ID),
	})
}

// --- Gallery albums: folders inside the local gallery ---

func (h *GalleryHandler) galleryAlbumID(c echo.Context) (uint, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		_ = respondError(c, http.StatusBadRequest, "invalid album id")
		return 0, false
	}
	return uint(id), true
}

func (h *GalleryHandler) galleryAlbumError(c echo.Context, err error) error {
	if errors.Is(err, service.ErrGalleryAlbumNotFound) {
		return respondError(c, http.StatusNotFound, "gallery album not found")
	}
	if handled, e := respondInUse(c, err); handled {
		return e
	}
	if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "not found") {
		return respondError(c, http.StatusBadRequest, err.Error())
	}
	return respondError(c, http.StatusInternalServerError, err.Error())
}

// CreateGalleryAlbum adds an empty album to the gallery. The list is served
// by GET /api/albums?source=gallery like every other source's albums.
// POST /api/gallery/albums  body: {name}
func (h *GalleryHandler) CreateGalleryAlbum(c echo.Context) error {
	var req struct {
		Name string `json:"name"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	album, err := service.CreateGalleryAlbum(h.db, req.Name)
	if err != nil {
		return h.galleryAlbumError(c, err)
	}
	return c.JSON(http.StatusCreated, album)
}

// UpdateGalleryAlbum renames an album.
// PUT /api/gallery/albums/:id  body: {name}
func (h *GalleryHandler) UpdateGalleryAlbum(c echo.Context) error {
	id, ok := h.galleryAlbumID(c)
	if !ok {
		return nil
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	album, err := service.RenameGalleryAlbum(h.db, id, req.Name)
	if err != nil {
		return h.galleryAlbumError(c, err)
	}
	return c.JSON(http.StatusOK, album)
}

// DeleteGalleryAlbum removes an album. Its photos stay in the gallery unless
// ?photos=true, which deletes them with their files.
// DELETE /api/gallery/albums/:id
func (h *GalleryHandler) DeleteGalleryAlbum(c echo.Context) error {
	id, ok := h.galleryAlbumID(c)
	if !ok {
		return nil
	}
	withPhotos := c.QueryParam("photos") == "true"
	removed, err := service.DeleteGalleryAlbum(h.db, id, withPhotos)
	if err != nil {
		return h.galleryAlbumError(c, err)
	}
	h.removePhotoFiles(removed)
	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":         "deleted",
		"photos_deleted": len(removed),
	})
}

// SetPhotoAlbum files a gallery photo under one album, or under none.
// PUT /api/gallery/photos/:id/album  body: {album_id} (null or 0 = unfiled)
func (h *GalleryHandler) SetPhotoAlbum(c echo.Context) error {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid photo id")
	}
	var req struct {
		AlbumID *uint `json:"album_id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	albumID := req.AlbumID
	if albumID != nil && *albumID == 0 {
		albumID = nil
	}
	if err := service.SetGalleryPhotoAlbum(h.db, uint(id), albumID); err != nil {
		return h.galleryAlbumError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}

// maxSelectedPhotos is how many photos one request may name.
const maxSelectedPhotos = 5000

// selectedPhotos checks the photos a request names, dropping repeated ones.
func selectedPhotos(ids []uint) ([]uint, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 || ids[0] == 0 {
		return nil, errors.New("ids must name photos")
	}
	if len(ids) > maxSelectedPhotos {
		return nil, fmt.Errorf("at most %d photos at a time", maxSelectedPhotos)
	}
	return ids, nil
}

// SetPhotosAlbum files several gallery photos under one album (null or 0 for
// none): all of them, or none when one isn't there.
// PUT /api/gallery/photos/album  body: {ids, album_id}
func (h *GalleryHandler) SetPhotosAlbum(c echo.Context) error {
	var req struct {
		IDs     []uint `json:"ids"`
		AlbumID *uint  `json:"album_id"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	ids, err := selectedPhotos(req.IDs)
	if err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}
	if req.AlbumID != nil && *req.AlbumID == 0 {
		req.AlbumID = nil
	}
	if err := service.SetGalleryPhotosAlbum(h.db, ids, req.AlbumID); err != nil {
		return h.galleryAlbumError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"status": "ok", "count": len(ids)})
}

// DeleteSelectedPhotos deletes the photos named, of any source. Ones already
// gone are skipped.
// POST /api/gallery/photos/delete  body: {ids}
func (h *GalleryHandler) DeleteSelectedPhotos(c echo.Context) error {
	var req struct {
		IDs []uint `json:"ids"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	ids, err := selectedPhotos(req.IDs)
	if err != nil {
		return respondError(c, http.StatusBadRequest, err.Error())
	}
	var items []model.Image
	if err := h.db.Select("id", "source", "file_path").Where("id IN ?", ids).Find(&items).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to find photos")
	}
	// The rows first: a file left behind is harmless, a row without one is not
	if err := h.db.Unscoped().Where("id IN ?", ids).Delete(&model.Image{}).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete from db")
	}
	h.removePhotoFiles(items)
	return c.JSON(http.StatusOK, map[string]any{"status": "deleted", "count": len(items)})
}

// removePhotoFiles deletes the files behind image rows that are already gone
// from the database: the originals of local sources (gallery uploads, Google
// imports) and any cached thumbnail.
func (h *GalleryHandler) removePhotoFiles(items []model.Image) {
	for _, item := range items {
		if item.Source == model.SourceGooglePhotos || item.Source == model.SourceGallery {
			if item.FilePath != "" {
				os.Remove(item.FilePath)
			}
		}
		os.Remove(filepath.Join(h.dataDir, "thumbnails", fmt.Sprintf("%d.jpg", item.ID)))
	}
}

func decodeImageDimensions(path string) (int, int, string) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, "landscape"
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, "landscape"
	}
	orientation := "landscape"
	if cfg.Height > cfg.Width {
		orientation = "portrait"
	}
	return cfg.Width, cfg.Height, orientation
}

// thumbnailImageTypes are the sniffed types a proxied thumbnail may have.
var thumbnailImageTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true,
}

// proxiedThumbnail serves what a photo service answered. From the dashboard's
// origin, and kept by clients for a day: only an image, never an error page.
func proxiedThumbnail(c echo.Context, item model.Image, data []byte) error {
	ctype := http.DetectContentType(data)
	if !thumbnailImageTypes[ctype] {
		log.Printf("thumbnail %d: %s answered with %s of %d bytes", item.ID, item.Source, ctype, len(data))
		return respondError(c, http.StatusBadGateway, "the photo service returned a non-image thumbnail")
	}
	c.Response().Header().Set("X-Content-Type-Options", "nosniff")
	c.Response().Header().Set("Cache-Control", "public, max-age=86400")
	return c.Blob(http.StatusOK, ctype, data)
}

// GetThumbnail serves the thumbnail for a photo.
// If it's a local/google photo, it serves/generates from disk.
// If it's a Synology photo, it proxies from Synology API.
// With ?size=large it is one to look at by itself, not in a grid.
func (h *GalleryHandler) GetThumbnail(c echo.Context) error {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid id")
	}

	var item model.Image
	if err := h.db.First(&item, id).Error; err != nil {
		return respondError(c, http.StatusNotFound, "photo not found")
	}
	large := c.QueryParam("size") == "large"
	// The small size, by the name each service has for it
	synologySize, immichSize, nextcloudSize := "small", "thumbnail", 256
	if large {
		synologySize, immichSize, nextcloudSize = "large", "preview", largeThumbnail
	}

	// Case 1: Synology (Proxy)
	if item.Source == model.SourceSynologyPhotos {
		// Synology thumbnail is fetched via service
		// Synology sizes: small, medium, large, original
		// Synology rows carry the photo id in ExternalID.
		synoID, _ := strconv.Atoi(item.ExternalID)
		svc, err := h.conns.SynologyForImage(item)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		thumbBytes, err := svc.GetPhoto(synoID, item.ThumbnailKey, synologySize)
		if err != nil {
			fmt.Printf("Failed to fetch synology thumbnail (ID=%s): %v\n", item.ExternalID, err)
			return respondError(c, http.StatusInternalServerError, "failed to fetch synology thumbnail")
		}
		return proxiedThumbnail(c, item, thumbBytes)
	}

	// Case 1b: Immich (Proxy)
	if item.Source == model.SourceImmich {
		svc, err := h.conns.ImmichForImage(item)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		thumbBytes, err := svc.GetPhoto(item.ExternalID, immichSize)
		if err != nil {
			fmt.Printf("Failed to fetch immich thumbnail (asset=%s): %v\n", item.ExternalID, err)
			return respondError(c, http.StatusInternalServerError, "failed to fetch immich thumbnail")
		}
		return proxiedThumbnail(c, item, thumbBytes)
	}

	// Case 1b': Nextcloud Memories (Proxy)
	if item.Source == model.SourceNextcloudMemories {
		svc, err := h.conns.NextcloudForImage(item)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		thumbBytes, err := svc.GetThumbnail(item.ExternalID, nextcloudSize)
		if err != nil {
			fmt.Printf("Failed to fetch nextcloud thumbnail (file=%s): %v\n", item.ExternalID, err)
			return respondError(c, http.StatusInternalServerError, "failed to fetch nextcloud thumbnail")
		}
		return proxiedThumbnail(c, item, thumbBytes)
	}

	// Case 1c: Search-topic sources (unsplash/pexels) store a remote image
	// URL in FilePath. Cache a generated thumbnail so the gallery doesn't refetch
	// the full image on every load.
	if strings.HasPrefix(item.FilePath, "http://") || strings.HasPrefix(item.FilePath, "https://") {
		thumbPath := filepath.Join(h.dataDir, "thumbnails", fmt.Sprintf("%d.jpg", item.ID))
		if _, err := os.Stat(thumbPath); err == nil && !large {
			c.Response().Header().Set("Cache-Control", "public, max-age=86400")
			return c.File(thumbPath)
		}
		tmpPath, err := h.downloadToTemp(item.FilePath)
		if err != nil {
			fmt.Printf("Failed to fetch remote image for thumbnail (ID=%d): %v\n", item.ID, err)
			return respondError(c, http.StatusBadGateway, "failed to fetch source image")
		}
		defer os.Remove(tmpPath)
		if large {
			return serveLargeThumbnail(c, item, tmpPath)
		}
		if err := h.generateThumbnail(tmpPath, thumbPath); err != nil {
			fmt.Printf("Thumbnail generation failed for %d: %v\n", item.ID, err)
			return respondError(c, http.StatusInternalServerError, "failed to generate thumbnail")
		}
		c.Response().Header().Set("Cache-Control", "public, max-age=86400")
		return c.File(thumbPath)
	}

	// Case 2: Local File (Google/Local)
	thumbPath := filepath.Join(h.dataDir, "thumbnails", fmt.Sprintf("%d.jpg", item.ID))

	// Check cache
	if _, err := os.Stat(thumbPath); err == nil && !large {
		c.Response().Header().Set("Cache-Control", "public, max-age=86400")
		return c.File(thumbPath)
	}

	// Generate from high-res file if missing
	if item.FilePath == "" {
		return respondError(c, http.StatusNotFound, "source file missing")
	}

	if _, err := os.Stat(item.FilePath); os.IsNotExist(err) {
		return respondError(c, http.StatusNotFound, "source file missing")
	}

	if large {
		return serveLargeThumbnail(c, item, item.FilePath)
	}
	if err := h.generateThumbnail(item.FilePath, thumbPath); err != nil {
		fmt.Printf("Thumbnail generation failed for %d: %v\n", item.ID, err)
		return respondError(c, http.StatusInternalServerError, "failed to generate thumbnail")
	}

	c.Response().Header().Set("Cache-Control", "public, max-age=86400")
	return c.File(thumbPath)
}

// largeThumbnail is the longest side of a large one, in pixels.
const largeThumbnail = 1280

// serveLargeThumbnail makes one for this request: they are looked at one by
// one, and too large to keep for every photo.
func serveLargeThumbnail(c echo.Context, item model.Image, srcPath string) error {
	data, err := largeThumbnailOf(srcPath)
	if err != nil {
		log.Printf("Large thumbnail of photo %d failed: %v", item.ID, err)
		return respondError(c, http.StatusInternalServerError, "failed to generate thumbnail")
	}
	return proxiedThumbnail(c, item, data)
}

func largeThumbnailOf(srcPath string) ([]byte, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := imageops.Decode(f)
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	// Not larger than the photo is
	scale := min(1, largeThumbnail/float64(max(1, bounds.Dx(), bounds.Dy())))
	w := max(1, int(math.Round(float64(bounds.Dx())*scale)))
	h := max(1, int(math.Round(float64(bounds.Dy())*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// downloadToTemp fetches url into a temp file and returns its path; the caller
// is responsible for removing it.
func (h *GalleryHandler) downloadToTemp(url string) (string, error) {
	resp, err := imageops.Download.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	f, err := os.CreateTemp("", "topicthumb-*.img")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, resp.Body); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (h *GalleryHandler) generateThumbnail(srcPath, destPath string) error {
	thumbsDir := filepath.Dir(destPath)
	if err := os.MkdirAll(thumbsDir, 0755); err != nil {
		return err
	}

	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	img, _, err := imageops.Decode(f)
	if err != nil {
		return err
	}

	// Resize logic (fit 400x240)
	bounds := img.Bounds()
	ratio := float64(bounds.Dx()) / float64(bounds.Dy())
	targetH := 240
	targetW := int(float64(targetH) * ratio)
	if targetW > 400 {
		targetW = 400
		targetH = int(float64(targetW) / ratio)
	}

	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)

	// Renamed into place: another request may read it at any time
	out, err := os.CreateTemp(thumbsDir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	err = jpeg.Encode(out, dst, &jpeg.Options{Quality: 80})
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(out.Name(), destPath)
}

// DeletePhoto deletes a single photo
func (h *GalleryHandler) DeletePhoto(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid id")
	}
	var item model.Image
	if err := h.db.First(&item, id).Error; err != nil {
		return respondError(c, http.StatusNotFound, "photo not found")
	}

	// Delete the row first. If we removed the file before the DB delete and
	// the DB delete then failed (e.g. SQLite contention), we'd be left with
	// a row pointing at a missing file. Orphaned files are easier to recover
	// from than orphaned rows.
	if err := h.db.Unscoped().Delete(&item).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete from db")
	}
	// Album memberships drop via ON DELETE CASCADE (this is an Unscoped hard
	// delete, so the cascade fires).

	// For local sources (gallery / google), drop the original file too.
	// Synology / Immich keep the original on the source, so nothing on disk.
	if item.Source == model.SourceGooglePhotos || item.Source == model.SourceGallery {
		if item.FilePath != "" {
			os.Remove(item.FilePath)
		}
	}
	// Any source may have a cached thumbnail (URL-based sources cache one on
	// first gallery view); remove it for all — a no-op when absent.
	os.Remove(filepath.Join(h.dataDir, "thumbnails", fmt.Sprintf("%d.jpg", item.ID)))

	return c.JSON(http.StatusOK, map[string]string{"status": "deleted"})
}

// DeletePhotos deletes all photos matching a source and/or connection filter
// (or all if no filter), e.g. DELETE /api/gallery/photos?source=google or
// ?connection_id=3.
func (h *GalleryHandler) DeletePhotos(c echo.Context) error {
	source := c.QueryParam("source")
	var connectionID int
	if cid := c.QueryParam("connection_id"); cid != "" {
		id, err := strconv.Atoi(cid)
		if err != nil || id <= 0 {
			return respondError(c, http.StatusBadRequest, "invalid connection_id")
		}
		connectionID = id
	}
	filter := func(q *gorm.DB) *gorm.DB {
		if source != "" {
			q = q.Where("source = ?", source)
		}
		if connectionID != 0 {
			q = q.Where("connection_id = ?", connectionID)
		}
		return q
	}

	var items []model.Image
	if err := filter(h.db.Model(&model.Image{}).Select("id", "source", "file_path")).
		Find(&items).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to find photos")
	}

	// Delete DB rows first; clean up files only after the DB delete succeeds
	// so a mid-operation failure leaves recoverable orphan files rather than
	// orphan rows pointing at missing files.
	if err := filter(h.db.Unscoped().Model(&model.Image{})).Delete(&model.Image{}).Error; err != nil {
		fmt.Printf("DeletePhotos failed: %v\n", err)
		return respondError(c, http.StatusInternalServerError, "failed to delete from db")
	}

	// Album memberships drop via ON DELETE CASCADE (Unscoped hard delete above).

	// Disable sync for the affected albums so an auto-sync doesn't immediately
	// re-import what was just deleted (no-op for sources without albums).
	// Gallery albums are the user's folders, not a sync selection: they stay
	// listed, empty, to be filled again.
	if (source != "" && source != model.SourceGallery) || connectionID != 0 {
		filter(h.db.Model(&model.Album{})).Update("sync_enabled", false)
	}

	for _, item := range items {
		if item.Source == model.SourceGooglePhotos || item.Source == model.SourceGallery {
			if item.FilePath != "" {
				os.Remove(item.FilePath)
			}
		}
		os.Remove(filepath.Join(h.dataDir, "thumbnails", fmt.Sprintf("%d.jpg", item.ID)))
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"status":  "deleted",
		"count":   len(items),
		"message": fmt.Sprintf("Deleted %d photos", len(items)),
	})
}
