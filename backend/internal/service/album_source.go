package service

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"gorm.io/gorm"
)

// RemoteAsset is the source-agnostic upsert payload for one asset. Each source
// maps its API response to this; it is the ONLY per-source difference the shared
// album-sync engine sees.
type RemoteAsset struct {
	ExternalID string // stable source id (immich UUID, synology id, unsplash/pexels id)
	// FilePath is how this source's downloader later fetches the bytes: a local
	// path for disk sources (immich/synology fetch by id instead), or the image
	// URL for URL-based sources (unsplash/pexels).
	FilePath     string
	Caption      string // optional (e.g. photographer credit)
	Width        int
	Height       int
	Orientation  string // "landscape"|"portrait"|"auto"; if "" the engine derives it from w/h
	ThumbnailKey string // optional (synology cache key)
	PhotoTakenAt *time.Time
	// PhotoDateLocal: PhotoTakenAt is a local wall-clock time (model.Image).
	PhotoDateLocal bool
}

// RemoteAlbum is a source album (or, for search-topic sources, a topic) to sync.
type RemoteAlbum struct {
	ExternalID string
	Name       string
	Passphrase string // optional (synology shared-album access token)
}

// AlbumSource syncs remote albums of assets into the local DB. The shared engine
// (SyncAlbumSource) drives it; a source implements just these three methods and
// the download, while the upsert/membership/prune/gc machinery is shared.
type AlbumSource interface {
	// Source returns the model.Source* constant this source owns.
	Source() string
	// ConnectionID is the connection whose albums this source syncs, or 0 for
	// sources that have no connections (topic sources): their albums are the
	// source's rows with a NULL connection_id.
	ConnectionID() uint
	// ListRemoteAlbums is used for a best-effort album-name refresh during sync.
	// May return nil (e.g. topic sources where the album name is the topic).
	ListRemoteAlbums() ([]RemoteAlbum, error)
	// FetchAlbumAssets returns the current assets for one synced album.
	FetchAlbumAssets(album model.Album) ([]RemoteAsset, error)
}

// SyncAlbumSource runs the shared import loop: for each sync-enabled album, fetch
// its assets, upsert images + memberships (pruning removed ones), refresh the
// album name, then GC images orphaned from every album. Returns total new images.
// A failing album doesn't stop the loop (its prior state is left untouched), but
// the failures are aggregated into the returned error so callers can surface
// them instead of reporting a silent "0 new photos" success — see issue #44.
// Generalizes what immich.go/synology.go's ImportPhotos each hand-rolled.
func SyncAlbumSource(db *gorm.DB, src AlbumSource) (int, error) {
	source := src.Source()
	sc := sourceScope{Source: source, ConnectionID: src.ConnectionID()}

	var albums []model.Album
	if err := sc.where(db.Model(&model.Album{})).Where("sync_enabled = ?", true).
		Find(&albums).Error; err != nil {
		return 0, err
	}

	// Albums unchecked since the last sync keep their membership rows, which
	// would shield their images from the orphan GC below. Drop them first so
	// a resync removes what the user deselected.
	pruneDisabledAlbumMemberships(db, sc)

	if len(albums) == 0 {
		gcOrphanImagesForSource(db, sc)
		log.Printf("%s sync: no albums enabled for sync", source)
		return 0, nil
	}

	// Best-effort metadata refresh for real albums: the name for display, and
	// the Synology share passphrase, which follows what the NAS reports now.
	// DSM can rotate the passphrase of a shared album, and a stale one would
	// fail every future fetch of that album with no way back. An owned album
	// may still hold the passphrase of a link it was shared out by (stored
	// before ListAlbums dropped those): the account reaches its own albums by
	// id, and DSM refuses album_id and passphrase together (error 120), so
	// that one has to go.
	remoteByExternalID := map[string]RemoteAlbum{}
	if list, e := src.ListRemoteAlbums(); e == nil {
		for _, a := range list {
			remoteByExternalID[a.ExternalID] = a
		}
	}

	total := 0
	var failures []string
	for _, album := range albums {
		// Only an album the listing returned says anything about its
		// passphrase. A listing that failed (NAS unreachable) or no longer
		// carries the album leaves the stored one alone.
		remote, listed := remoteByExternalID[album.ExternalID]
		if listed && album.Kind == model.AlbumKindReal &&
			remote.Passphrase != album.SharePassphrase {
			album.SharePassphrase = remote.Passphrase
			if e := db.Model(&model.Album{}).Where("id = ?", album.ID).
				Update("share_passphrase", remote.Passphrase).Error; e != nil {
				log.Printf("%s: update album %d passphrase: %v", source, album.ID, e)
			}
		}

		assets, err := src.FetchAlbumAssets(album)
		if err != nil {
			log.Printf("%s: fetch album %q (%s) failed: %v", source, album.Name, album.ExternalID, err)
			failures = append(failures, fmt.Sprintf("%s: %v", album.Name, err))
			continue // leave the album's prior state + count untouched
		}
		newCount, _, err := upsertAlbumAssets(db, sc, album.ID, assets)
		if err != nil {
			log.Printf("%s: import album %q (%s) failed: %v", source, album.Name, album.ExternalID, err)
			failures = append(failures, fmt.Sprintf("%s: %v", album.Name, err))
			continue
		}
		total += newCount

		updates := map[string]interface{}{"updated_at": time.Now()}
		if album.Kind == model.AlbumKindReal && remote.Name != "" {
			updates["name"] = remote.Name
		}
		if err := db.Model(&model.Album{}).Where("id = ?", album.ID).Updates(updates).Error; err != nil {
			log.Printf("%s: update album %d (%q): %v", source, album.ID, album.Name, err)
		}
	}

	gcOrphanImagesForSource(db, sc)
	log.Printf("%s sync complete: %d new photos across %d album(s)", source, total, len(albums))
	if len(failures) > 0 {
		return total, fmt.Errorf("%d of %d album(s) failed to sync — %s",
			len(failures), len(albums), strings.Join(failures, "; "))
	}
	return total, nil
}

// upsertAlbumAssets upserts image rows + (asset, album) membership rows for one
// album, then prunes memberships for assets no longer present. Dedup is by
// external_id within the scope (one connection, or the connection-less rows of
// a source). The whole album is one transaction so a mid-import failure rolls
// back cleanly. Returns new image count + member count.
func upsertAlbumAssets(db *gorm.DB, sc sourceScope, albumID uint, assets []RemoteAsset) (newCount, memberCount int, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		// Batch-load existing image ids by external id (one query).
		idByExt := make(map[string]uint, len(assets))
		if len(assets) > 0 {
			extIDs := make([]string, 0, len(assets))
			for _, a := range assets {
				extIDs = append(extIDs, a.ExternalID)
			}
			var existing []model.Image
			if e := sc.where(tx.Model(&model.Image{})).Where("external_id IN ?", extIDs).
				Find(&existing).Error; e != nil {
				return e
			}
			for _, im := range existing {
				idByExt[im.ExternalID] = im.ID
			}
		}

		// Insert assets we don't have yet.
		for _, a := range assets {
			if a.ExternalID == "" {
				continue
			}
			if _, ok := idByExt[a.ExternalID]; ok {
				continue
			}
			orientation := a.Orientation
			if orientation == "" {
				orientation = determineOrientation(a.Width, a.Height, "")
			}
			img := model.Image{
				Source:         sc.Source,
				ConnectionID:   sc.connectionRef(),
				ExternalID:     a.ExternalID,
				FilePath:       a.FilePath,
				Caption:        a.Caption,
				Width:          a.Width,
				Height:         a.Height,
				Orientation:    orientation,
				ThumbnailKey:   a.ThumbnailKey,
				PhotoTakenAt:   a.PhotoTakenAt,
				PhotoDateLocal: a.PhotoDateLocal,
				CreatedAt:      time.Now(),
				Status:         "pending",
			}
			if e := tx.Create(&img).Error; e != nil {
				return e
			}
			idByExt[a.ExternalID] = img.ID
			newCount++
		}

		// Existing memberships for this album (one query) → only create missing.
		var memIDs []uint
		tx.Model(&model.ImageAlbumMembership{}).Where("album_id = ?", albumID).Pluck("image_id", &memIDs)
		hasMem := make(map[uint]bool, len(memIDs))
		for _, id := range memIDs {
			hasMem[id] = true
		}

		seen := make([]uint, 0, len(assets))
		var newMems []model.ImageAlbumMembership
		for _, a := range assets {
			imgID := idByExt[a.ExternalID]
			if imgID == 0 {
				continue
			}
			seen = append(seen, imgID)
			memberCount++
			if !hasMem[imgID] {
				hasMem[imgID] = true
				newMems = append(newMems, model.ImageAlbumMembership{ImageID: imgID, AlbumID: albumID})
			}
		}
		if len(newMems) > 0 {
			if e := tx.CreateInBatches(&newMems, 200).Error; e != nil {
				return e
			}
		}

		// Prune memberships for assets no longer in the album.
		prune := tx.Where("album_id = ?", albumID)
		if len(seen) > 0 {
			prune = prune.Where("image_id NOT IN ?", seen)
		}
		return prune.Delete(&model.ImageAlbumMembership{}).Error
	})
	if err != nil {
		return 0, 0, err
	}
	return newCount, memberCount, nil
}

// refuseDisablingUsedAlbums returns an InUseError when a currently enabled
// real album of the scope that is not in wantIDs is one some frame draws
// from. Virtual albums are checked by the Immich caller, which manages them.
func refuseDisablingUsedAlbums(tx *gorm.DB, sc sourceScope, wantIDs []string) error {
	q := sc.where(tx.Model(&model.Album{})).Where("kind = ? AND sync_enabled = ?", model.AlbumKindReal, true)
	if len(wantIDs) > 0 {
		q = q.Where("external_id NOT IN ?", wantIDs)
	}
	var going []model.Album
	if err := q.Find(&going).Error; err != nil {
		return err
	}
	return refuseIfAlbumsUsed(tx, going)
}

// refuseIfAlbumsUsed is the shared check: an InUseError naming the albums
// and the frames, or nil when no frame draws from any of them.
func refuseIfAlbumsUsed(tx *gorm.DB, going []model.Album) error {
	if len(going) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(going))
	for _, a := range going {
		ids = append(ids, a.ID)
	}
	users, err := FramesUsingAlbums(tx, ids)
	if err != nil || len(users) == 0 {
		return err
	}
	// Name only the albums those frames actually use.
	var used []string
	for _, a := range going {
		u, e := FramesUsingAlbums(tx, []uint{a.ID})
		if e != nil {
			return e
		}
		if len(u) > 0 {
			used = append(used, fmt.Sprintf("%q", a.Name))
		}
	}
	return &InUseError{What: "the album " + strings.Join(used, ", "), Devices: users}
}

// Memory modes: which years an "on this day" collection (Immich Memories,
// Nextcloud On This Day) draws from. See issue #32.
const (
	MemoryModeAll    = "all"    // every past year flattened into one pool (default)
	MemoryModeLatest = "latest" // only the most recent year
)

// VirtualSelection says which library-wide collections of a source (Immich,
// Nextcloud Memories) are picked alongside its real albums.
type VirtualSelection struct {
	All, Favorites, Memories bool
}

// setSyncAlbumsWithVirtual is SetSyncAlbums for sources that also offer
// virtual albums: realIDs plus the picked virtual collections become the
// sync-enabled set and every other album row of the scope is disabled.
// nameByID names the real albums (falling back to the id); memoriesName is
// what the source calls its "on this day" collection. An album (real or
// virtual) some frame is limited to cannot be deselected (InUseError).
// Images of the deselected albums are removed right away (metadata only; a
// re-check plus resync re-imports them).
func setSyncAlbumsWithVirtual(db *gorm.DB, sc sourceScope, realIDs []string, nameByID map[string]string, v VirtualSelection, memoriesName string) error {
	desired := map[string]model.Album{}
	for _, id := range realIDs {
		if id == "" {
			continue
		}
		name := nameByID[id]
		if name == "" {
			name = id
		}
		desired[id] = model.Album{
			Source: sc.Source, ConnectionID: sc.connectionRef(), ExternalID: id,
			Kind: model.AlbumKindReal, Name: name, SyncEnabled: true,
		}
	}
	addVirtual := func(on bool, ext, name string) {
		if on {
			desired[ext] = model.Album{
				Source: sc.Source, ConnectionID: sc.connectionRef(), ExternalID: ext,
				Kind: model.AlbumKindVirtual, Name: name, SyncEnabled: true,
			}
		}
	}
	addVirtual(v.All, model.VirtualAll, "All Photos")
	addVirtual(v.Favorites, model.VirtualFavorites, "Favorites")
	addVirtual(v.Memories, model.VirtualMemories, memoriesName)
	return applySyncSelection(db, sc, desired)
}

// applySyncSelection makes desired (keyed by external id) the scope's
// sync-enabled albums and disables every other album row. A blank Name keeps
// a stored album's name; a blank SharePassphrase keeps its passphrase. An
// album some frame is limited to cannot be deselected (InUseError).
func applySyncSelection(db *gorm.DB, sc sourceScope, desired map[string]model.Album) error {
	// An album (real or virtual) some frame is limited to stays: its photos
	// would go and the frame would have nothing to show.
	var going []model.Album
	sc.where(db.Model(&model.Album{})).Where("sync_enabled = ?", true).Find(&going)
	kept := going[:0]
	for _, a := range going {
		if _, ok := desired[a.ExternalID]; !ok {
			kept = append(kept, a)
		}
	}
	if err := refuseIfAlbumsUsed(db, kept); err != nil {
		return err
	}

	// Upsert desired albums (enabled); disable everything else. One
	// transaction, so a failed write leaves the old selection whole.
	err := db.Transaction(func(tx *gorm.DB) error {
		for ext, a := range desired {
			var existing model.Album
			if err := sc.where(tx.Model(&model.Album{})).Where("external_id = ?", ext).
				Limit(1).Find(&existing).Error; err != nil {
				return err
			}
			if existing.ID == 0 {
				a.UpdatedAt = time.Now()
				if a.Name == "" {
					a.Name = ext
				}
				if err := tx.Create(&a).Error; err != nil {
					return fmt.Errorf("create album %s: %w", ext, err)
				}
				continue
			}
			updates := map[string]interface{}{"sync_enabled": true, "kind": a.Kind}
			if a.Name != "" {
				updates["name"] = a.Name
			}
			if a.SharePassphrase != "" {
				updates["share_passphrase"] = a.SharePassphrase
			}
			if err := tx.Model(&model.Album{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
				return fmt.Errorf("update album %s: %w", ext, err)
			}
		}
		keep := make([]string, 0, len(desired))
		for ext := range desired {
			keep = append(keep, ext)
		}
		q := sc.where(tx.Model(&model.Album{})).Where("sync_enabled = ?", true)
		if len(keep) > 0 {
			q = q.Where("external_id NOT IN ?", keep)
		}
		return q.Update("sync_enabled", false).Error
	})
	if err != nil {
		return err
	}

	// Drop the deselected albums' images right away (covers virtual albums
	// too, which the shared SetSyncAlbums doesn't manage).
	pruneDisabledAlbumMemberships(db, sc)
	gcOrphanImagesForSource(db, sc)
	return nil
}

// countAlbums returns how many album rows exist for a source and how many of
// them are sync-enabled. Callers use the pair to tell "the album picker has
// never been used here" (total == 0, fall back to the legacy single-album
// settings) from "the picker is in use and everything is deselected"
// (total > 0, enabled == 0).
func countAlbums(db *gorm.DB, sc sourceScope) (total, enabled int64) {
	if err := sc.where(db.Model(&model.Album{})).Count(&total).Error; err != nil {
		log.Printf("%s: count albums: %v", sc, err)
		return 0, 0
	}
	if err := sc.where(db.Model(&model.Album{})).Where("sync_enabled = ?", true).
		Count(&enabled).Error; err != nil {
		log.Printf("%s: count sync-enabled albums: %v", sc, err)
		return total, 0
	}
	return total, enabled
}

// SetSyncAlbums marks the given albums sync-enabled (creating rows as needed) and
// disables every other REAL album for the source. Virtual albums (e.g. Immich
// all/favorites/memories) are left untouched -- the caller manages those. Shared
// by immich/synology album selection and by topic-source topic management.
// Images of the deselected albums are removed immediately (metadata only; a
// re-check plus resync re-imports them), matching topic-source behavior. An
// album some frame is limited to cannot be deselected (InUseError): its
// photos would go and the frame would have nothing to show.
func SetSyncAlbums(db *gorm.DB, sc sourceScope, albums []RemoteAlbum) error {
	err := db.Transaction(func(tx *gorm.DB) error {
		wantIDs := make([]string, 0, len(albums))
		for _, a := range albums {
			wantIDs = append(wantIDs, a.ExternalID)
		}
		if err := refuseDisablingUsedAlbums(tx, sc, wantIDs); err != nil {
			return err
		}
		for _, a := range albums {
			var existing model.Album
			err := sc.where(tx.Model(&model.Album{})).Where("external_id = ?", a.ExternalID).First(&existing).Error
			switch {
			case err == gorm.ErrRecordNotFound:
				if e := tx.Create(&model.Album{
					Source:          sc.Source,
					ConnectionID:    sc.connectionRef(),
					ExternalID:      a.ExternalID,
					Name:            a.Name,
					Kind:            model.AlbumKindReal,
					SyncEnabled:     true,
					SharePassphrase: a.Passphrase,
				}).Error; e != nil {
					return e
				}
			case err == nil:
				updates := map[string]interface{}{"sync_enabled": true}
				if a.Name != "" {
					updates["name"] = a.Name
				}
				// Only overwrite a stored passphrase with a real one: sources
				// without passphrases pass "", and so does Synology when the
				// NAS was unreachable while the user saved the selection.
				if a.Passphrase != "" {
					updates["share_passphrase"] = a.Passphrase
				}
				if e := tx.Model(&model.Album{}).Where("id = ?", existing.ID).
					Updates(updates).Error; e != nil {
					return e
				}
			default:
				return err
			}
		}

		// Disable real albums no longer wanted.
		q := sc.where(tx.Model(&model.Album{})).Where("kind = ?", model.AlbumKindReal)
		if len(wantIDs) > 0 {
			q = q.Where("external_id NOT IN ?", wantIDs)
		}
		return q.Update("sync_enabled", false).Error
	})
	if err != nil {
		return err
	}
	// Drop the deselected albums' images right away instead of waiting for the
	// next sync, so the gallery reflects the new selection immediately.
	pruneDisabledAlbumMemberships(db, sc)
	gcOrphanImagesForSource(db, sc)
	return nil
}
