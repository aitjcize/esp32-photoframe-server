package handler

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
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
		PhotoTakenAt *time.Time `json:"photo_taken_at"`
		Caption      string     `json:"caption"`
		Width        int        `json:"width"`
		Height       int        `json:"height"`
		Orientation  string     `json:"orientation"`
		Source       string     `json:"source"`
		ConnectionID *uint      `json:"connection_id"`
	}

	var photos []PhotoResponse
	for _, item := range items {
		photos = append(photos, PhotoResponse{
			ID:           item.ID,
			ThumbnailURL: fmt.Sprintf("api/gallery/thumbnail/%d", item.ID),
			CreatedAt:    item.CreatedAt,
			PhotoTakenAt: item.PhotoTakenAt,
			Caption:      item.Caption,
			Width:        item.Width,
			Height:       item.Height,
			Orientation:  item.Orientation,
			Source:       item.Source,
			ConnectionID: item.ConnectionID,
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
// gallery album to file the photo under).
func (h *GalleryHandler) UploadPhoto(c echo.Context) error {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		return respondError(c, http.StatusBadRequest, "file is required")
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
		FilePath:    destPath,
		Source:      model.SourceGallery,
		UserID:      1,
		Status:      "pending",
		CreatedAt:   time.Now(),
		Caption:     c.FormValue("caption"),
		Width:       width,
		Height:      height,
		Orientation: orientation,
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
		"id":            img.ID,
		"caption":       img.Caption,
		"width":         img.Width,
		"height":        img.Height,
		"orientation":   img.Orientation,
		"source":        img.Source,
		"album_id":      albumID,
		"created_at":    img.CreatedAt,
		"thumbnail_url": fmt.Sprintf("api/gallery/thumbnail/%d", img.ID),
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

	// Case 1: Synology (Proxy)
	if item.Source == model.SourceSynologyPhotos {
		// Synology thumbnail is fetched via service
		// We request 'small' (typically ~256px) or 'medium'
		// Synology sizes: small, medium, large, original
		// Synology rows carry the photo id in ExternalID.
		synoID, _ := strconv.Atoi(item.ExternalID)
		svc, err := h.conns.SynologyForImage(item)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		thumbBytes, err := svc.GetPhoto(synoID, item.ThumbnailKey, "small")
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
		thumbBytes, err := svc.GetPhoto(item.ExternalID, "thumbnail")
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
		thumbBytes, err := svc.GetThumbnail(item.ExternalID)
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
		if _, err := os.Stat(thumbPath); err == nil {
			c.Response().Header().Set("Cache-Control", "public, max-age=86400")
			return c.File(thumbPath)
		}
		tmpPath, err := h.downloadToTemp(item.FilePath)
		if err != nil {
			fmt.Printf("Failed to fetch remote image for thumbnail (ID=%d): %v\n", item.ID, err)
			return respondError(c, http.StatusBadGateway, "failed to fetch source image")
		}
		defer os.Remove(tmpPath)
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
	if _, err := os.Stat(thumbPath); err == nil {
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

	if err := h.generateThumbnail(item.FilePath, thumbPath); err != nil {
		fmt.Printf("Thumbnail generation failed for %d: %v\n", item.ID, err)
		return respondError(c, http.StatusInternalServerError, "failed to generate thumbnail")
	}

	c.Response().Header().Set("Cache-Control", "public, max-age=86400")
	return c.File(thumbPath)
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

// URL Proxy Handlers

type CreateURLSourceRequest struct {
	URL       string `json:"url"`
	DeviceIDs []uint `json:"device_ids"`
}

func (h *GalleryHandler) CreateURLSource(c echo.Context) error {
	req := new(CreateURLSourceRequest)
	if err := c.Bind(req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	if req.URL == "" {
		return respondError(c, http.StatusBadRequest, "url is required")
	}

	// Create URL Source Record
	src := model.URLSource{
		URL:       req.URL,
		CreatedAt: time.Now(),
	}

	if err := h.db.Create(&src).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to create url source")
	}

	// Create Bindings
	if len(req.DeviceIDs) > 0 {
		for _, devID := range req.DeviceIDs {
			mapping := model.DeviceURLMapping{
				DeviceID:    devID,
				URLSourceID: src.ID,
			}
			if err := h.db.Create(&mapping).Error; err != nil {
				fmt.Printf("Failed to create binding for dev %d url %d: %v\n", devID, src.ID, err)
			}
		}
	}

	return c.JSON(http.StatusCreated, src)
}

func (h *GalleryHandler) ListURLSources(c echo.Context) error {
	var sources []model.URLSource
	if err := h.db.Find(&sources).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to list url sources")
	}

	// Fetch Mappings
	type URLSourceResponse struct {
		ID        uint      `json:"id"`
		URL       string    `json:"url"`
		CreatedAt time.Time `json:"created_at"`
		DeviceIDs []uint    `json:"device_ids"`
	}

	resp := []URLSourceResponse{}

	// Collecting Bindings
	// Opt: Pre-fetch all mappings
	mappings := []model.DeviceURLMapping{}
	h.db.Find(&mappings)
	bindingMap := make(map[uint][]uint)
	for _, m := range mappings {
		bindingMap[m.URLSourceID] = append(bindingMap[m.URLSourceID], m.DeviceID)
	}

	for _, s := range sources {
		resp = append(resp, URLSourceResponse{
			ID:        s.ID,
			URL:       s.URL,
			CreatedAt: s.CreatedAt,
			DeviceIDs: bindingMap[s.ID],
		})
	}

	return c.JSON(http.StatusOK, resp)
}

func (h *GalleryHandler) DeleteURLSource(c echo.Context) error {
	// Parsed, not passed through: GORM reads a string condition as SQL, so
	// an id of "1=1" deleted every URL source
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid id")
	}
	// device_url_mappings for this source drop via ON DELETE CASCADE.
	if err := h.db.Delete(&model.URLSource{}, id).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete url source")
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *GalleryHandler) UpdateURLSource(c echo.Context) error {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid id")
	}
	req := new(CreateURLSourceRequest)
	if err := c.Bind(req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	if req.URL == "" {
		return respondError(c, http.StatusBadRequest, "url is required")
	}

	// Update Source
	var src model.URLSource
	if err := h.db.First(&src, id).Error; err != nil {
		return respondError(c, http.StatusNotFound, "url source not found")
	}
	src.URL = req.URL
	if err := h.db.Save(&src).Error; err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to update url source")
	}

	// Re-create bindings
	// 1. Delete old
	h.db.Where("url_source_id = ?", id).Delete(&model.DeviceURLMapping{})

	// 2. Add new
	if len(req.DeviceIDs) > 0 {
		for _, devID := range req.DeviceIDs {
			mapping := model.DeviceURLMapping{
				DeviceID:    devID,
				URLSourceID: src.ID,
			}
			h.db.Create(&mapping)
		}
	}

	return c.JSON(http.StatusOK, src)
}
