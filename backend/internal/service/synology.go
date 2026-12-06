package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/synology"
	"gorm.io/gorm"
)

// loginRetryCooldown is how long background callers (thumbnail proxying,
// auto-sync) wait after a failed login before trying again. Without it, a
// burst of gallery thumbnail requests against an expired session each retries
// the login serially under s.mu, blocking the explicit Connect/Test request
// for minutes.
const loginRetryCooldown = 30 * time.Second

// SynologyService talks to one Synology Photos account: the connection row it
// was built for. Configuration is read from the row on every use; the DSM
// session (sid/did/token) is kept in the row's state column so it survives
// restarts without racing a user edit of the config.
type SynologyService struct {
	db     *gorm.DB
	conns  *ConnectionStore
	id     uint
	client *synology.Client
	mu     sync.Mutex
	// lastLoginFail and loginGen are guarded by mu. loginGen counts
	// successful logins so relogin can detect that another request already
	// re-authenticated the session.
	lastLoginFail time.Time
	loginGen      uint64
	autoSync      *AutoSyncScheduler
	// folderNames (guarded by mu) is the last folder listing's paths by
	// external id, so a save needn't walk the tree again.
	folderNames map[string]string
}

// NewSynologyService builds the service for connection id.
func NewSynologyService(db *gorm.DB, conns *ConnectionStore, id uint) *SynologyService {
	svc := &SynologyService{db: db, conns: conns, id: id}
	svc.autoSync = NewAutoSyncScheduler(AutoSyncSchedulerOptions{
		Name:         fmt.Sprintf("Synology#%d", id),
		IsConfigured: svc.isAutoSyncConfigured,
		GetConfig:    svc.getAutoSyncConfig,
		RunSync:      svc.resyncInternal,
	})
	return svc
}

// StartAutoSync starts background synchronization for Synology photos.
func (s *SynologyService) StartAutoSync() {
	s.autoSync.Start()
}

// Stop ends the auto-sync loop; used when the connection is deleted.
func (s *SynologyService) Stop() {
	s.autoSync.Stop()
}

// Reconfigure is called after the connection row changed: the next call logs
// in again with the new settings, and the auto-sync timer is re-armed.
func (s *SynologyService) Reconfigure() {
	s.mu.Lock()
	s.client = nil
	s.mu.Unlock()
	s.autoSync.TriggerReset()
}

// ConnectionID implements AlbumSource.
func (s *SynologyService) ConnectionID() uint { return s.id }

// scope is this connection's album/image pool.
func (s *SynologyService) scope() sourceScope {
	return sourceScope{Source: model.SourceSynologyPhotos, ConnectionID: s.id}
}

// config loads the connection row with its decoded config and state.
func (s *SynologyService) config() (model.Connection, model.SynologyConfig, model.SynologyState, error) {
	c, err := s.conns.Get(s.id)
	if err != nil {
		return c, model.SynologyConfig{}, model.SynologyState{}, err
	}
	return c, c.SynologyConfig(), c.SynologyState(), nil
}

// saveState persists the DSM session. Best-effort: a failure is logged, the
// in-memory client still has the session.
func (s *SynologyService) saveState(st model.SynologyState) {
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	if err := s.conns.SetState(s.id, string(b)); err != nil {
		log.Printf("synology#%d: save session: %v", s.id, err)
	}
}

func (s *SynologyService) isAutoSyncConfigured() bool {
	c, cfg, _, err := s.config()
	if err != nil || !c.Enabled || cfg.URL == "" || cfg.Account == "" || cfg.Password == "" {
		return false
	}
	// The album picker owns the selection (issue #54); the legacy
	// synology_album_id became a row in the connections migration.
	_, enabled := countAlbums(s.db, s.scope())
	return enabled > 0
}

func (s *SynologyService) getAutoSyncConfig() (bool, time.Duration) {
	_, cfg, _, err := s.config()
	if err != nil {
		return false, time.Hour
	}
	return autoSyncConfig(cfg.AutoSyncEnabled, cfg.AutoSyncIntervalMinutes)
}

// ensureClient initializes and logs in the client if needed and returns it.
// Callers use the returned pointer for the whole operation: Reconfigure may
// drop s.client at any time (a rename, a changed sync interval), and a pointer
// taken once stays valid even when the next caller gets a fresh client. force
// bypasses the failed-login cooldown and is reserved for explicit user actions
// (Connect/Test); background callers fail fast while the cooldown is active.
func (s *SynologyService) ensureClient(otpCode string, force bool) (*synology.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, cfg, st, err := s.config()
	if err != nil {
		return nil, err
	}
	baseURL, account, password := cfg.URL, cfg.Account, cfg.Password
	savedSID, savedDID, savedToken := st.SID, st.DID, st.Token
	insecure := cfg.SkipCert

	if baseURL == "" || account == "" || password == "" {
		return nil, errors.New("synology credentials not configured")
	}

	var parsedURL *url.URL

	// If client exists and has same config, check connectivity or session
	if s.client == nil || s.client.BaseURL != baseURL || s.client.Account != account {
		c, err := synology.NewClient(baseURL, account, password, insecure)
		if err != nil {
			return nil, err
		}
		s.client = c
		// Restore SID, DID and SynoToken if available
		if savedSID != "" {
			s.client.SID = savedSID
			s.client.DID = savedDID
			s.client.SynoToken = savedToken

			// Set cookies in the jar
			parsedURL, err = url.Parse(baseURL)
			if err == nil && s.client.Jar() != nil {
				cookies := []*http.Cookie{
					{Name: "id", Value: savedSID, Path: "/"},
				}
				if savedDID != "" {
					cookies = append(cookies, &http.Cookie{Name: "did", Value: savedDID, Path: "/"})
				}
				s.client.Jar().SetCookies(parsedURL, cookies)
			}
		}
	}

	// Login if no SID or if explicitly requested (otpCode provided implies re-login attempt?)
	if s.client.SID == "" || otpCode != "" {
		if !force && time.Since(s.lastLoginFail) < loginRetryCooldown {
			return nil, errors.New("synology login recently failed; waiting before retrying")
		}
		if err := s.client.Login(otpCode); err != nil {
			s.lastLoginFail = time.Now()
			return nil, err
		}
		s.lastLoginFail = time.Time{}
		s.loginGen++
	}

	// Persist the session (SID, DID and the SynoToken the login produced) when
	// anything changed, so a restart resumes it instead of logging in again.
	if s.client.SID != savedSID || s.client.DID != savedDID || s.client.SynoToken != savedToken {
		s.saveState(model.SynologyState{SID: s.client.SID, DID: s.client.DID, Token: s.client.SynoToken})
	}

	return s.client, nil
}

// Connected reports whether a DSM session is stored for this connection.
func (s *SynologyService) Connected() bool {
	_, _, st, err := s.config()
	return err == nil && st.SID != ""
}

func (s *SynologyService) Logout() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.client != nil {
		_ = s.client.Logout()
		s.client = nil
	}
	b, _ := json.Marshal(model.SynologyState{})
	return s.conns.SetState(s.id, string(b))
}

func (s *SynologyService) TestConnection(otpCode string) error {
	// Force login to test
	s.mu.Lock()
	// reset client to force reload settings (but ensureClient handles it)
	s.client = nil
	s.mu.Unlock()

	_, err := s.ensureClient(otpCode, true)
	return err
}

func (s *SynologyService) GetPhoto(id int, cacheKeyStr, size string) ([]byte, error) {
	c, err := s.ensureClient("", false)
	if err != nil {
		return nil, err
	}

	// 1. Find photo in DB to get stored cache key. Match on external_id (the
	// synology id as a string), which the shared sync engine populates.
	var img model.Image
	if err := s.scope().where(s.db.Model(&model.Image{})).Where("external_id = ?", strconv.Itoa(id)).First(&img).Error; err != nil {
		// Fallback if not found in DB
		gen := s.loginGeneration()
		data, getErr := c.GetPhoto(id, cacheKeyStr, size, synology.AlbumRef{}, c.SynoToken)
		if s.isAuthExpired(getErr) {
			c, reErr := s.relogin(gen)
			if reErr != nil {
				return nil, reErr
			}
			return c.GetPhoto(id, cacheKeyStr, size, synology.AlbumRef{}, c.SynoToken)
		}
		return data, getErr
	}

	// 2. Resolve the album for this photo (membership first, then the legacy
	// global setting) so multi-album photos are fetched with the right album,
	// and shared albums with the passphrase that grants access.
	ref := s.albumRefForImage(img.ID)

	gen := s.loginGeneration()
	data, err := c.GetPhoto(id, img.ThumbnailKey, size, ref, c.SynoToken)
	if s.isAuthExpired(err) {
		c, reErr := s.relogin(gen)
		if reErr != nil {
			return nil, reErr
		}
		return c.GetPhoto(id, img.ThumbnailKey, size, ref, c.SynoToken)
	}
	return data, err
}

// albumRefForImage returns the Synology album the image belongs to via
// membership — its id plus, for a shared album, the passphrase needed to read
// it — else the zero ref. Folders and All Photos are the account's own
// Personal Space, read without a ref.
func (s *SynologyService) albumRefForImage(imageID uint) synology.AlbumRef {
	var row struct {
		ExternalID      string
		SharePassphrase string
	}
	s.db.Model(&model.ImageAlbumMembership{}).
		Select("albums.external_id, albums.share_passphrase").
		Joins("JOIN albums ON albums.id = image_album_memberships.album_id").
		Where("image_album_memberships.image_id = ? AND albums.connection_id = ? AND albums.kind = ?",
			imageID, s.id, model.AlbumKindReal).
		Limit(1).Scan(&row)
	if row.ExternalID != "" {
		if n, err := strconv.Atoi(row.ExternalID); err == nil {
			return synology.AlbumRef{ID: n, Passphrase: row.SharePassphrase}
		}
	}
	return synology.AlbumRef{}
}

// loginGeneration returns the current successful-login counter. Callers
// capture it before a client call so relogin can tell whether the session
// that failed is still the current one.
func (s *SynologyService) loginGeneration() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loginGen
}

// relogin clears the expired session, re-authenticates and returns the client
// to continue with. The saved DID (device token) allows bypassing 2FA on
// trusted devices. gen is the login generation the caller observed before its
// request failed; if another request already re-authenticated since, no new
// login happens, so concurrent auth-expired requests (e.g. a burst of gallery
// thumbnails) share a single login instead of each re-logging-in serially.
func (s *SynologyService) relogin(gen uint64) (*synology.Client, error) {
	s.mu.Lock()
	stale := s.loginGen == gen
	if stale && s.client != nil {
		s.client.SID = ""
	}
	s.mu.Unlock()
	if stale {
		log.Printf("Synology#%d session expired, attempting re-login with saved device token", s.id)
	}
	return s.ensureClient("", false)
}

func (s *SynologyService) isAuthExpired(err error) bool {
	return err != nil && strings.Contains(err.Error(), "code: 119")
}

// Page sizes and safety bounds for DSM list calls. DSM pages with
// offset/limit and gives no total, so a listing ends at the first short page;
// the bounds only stop a server that keeps returning full pages (e.g. one that
// ignores offset) from looping forever. See issue #56.
const (
	synologyAlbumPageSize = 100
	// synologyMaxAlbumPages caps an album listing at 10,000 albums.
	synologyMaxAlbumPages = 100
	synologyPhotoPageSize = 500
	// synologyMaxAlbumPhotos caps a single album's photo listing.
	synologyMaxAlbumPhotos = 100000
	synologyFolderPageSize = 500
	// synologyFolderPrefix marks a folder's external id; an album's is its
	// bare number.
	synologyFolderPrefix = "folder:"
)

// synologyMaxFolders caps a folder tree walk (a var for tests).
var synologyMaxFolders = 5000

// SynologyFolderExternalID is the external id a folder is stored and picked by.
func SynologyFolderExternalID(id int) string {
	return synologyFolderPrefix + strconv.Itoa(id)
}

func parseSynologyFolderExternalID(ext string) (int, bool) {
	rest, ok := strings.CutPrefix(ext, synologyFolderPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(rest)
	return id, err == nil && id > 0
}

// withRelogin runs fn, and again on a fresh session (stored back in *c) when
// the first answer says the session expired.
func withRelogin[T any](s *SynologyService, c **synology.Client, fn func(*synology.Client) (T, error)) (T, error) {
	gen := s.loginGeneration()
	v, err := fn(*c)
	if s.isAuthExpired(err) {
		fresh, reErr := s.relogin(gen)
		if reErr != nil {
			var zero T
			return zero, reErr
		}
		*c = fresh
		v, err = fn(fresh)
	}
	return v, err
}

// pageSynology calls fetch with increasing offsets until it returns a short
// page, or until maxPages full pages have been read, in which case the result
// is truncated and a warning names what was cut off.
func pageSynology[T any](what string, pageSize, maxPages int, fetch func(offset, limit int) ([]T, error)) ([]T, error) {
	var all []T
	for page := 0; page < maxPages; page++ {
		batch, err := fetch(page*pageSize, pageSize)
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < pageSize {
			return all, nil
		}
	}
	log.Printf("synology: %s: stopped after %d pages (%d items); the rest is not listed",
		what, maxPages, len(all))
	return all, nil
}

// ListFolders returns every Personal Space folder, sorted by path.
func (s *SynologyService) ListFolders() ([]synology.Folder, error) {
	c, err := s.ensureClient("", false)
	if err != nil {
		return nil, err
	}
	folders, err := s.folderTree(&c, 0)
	if err != nil && !errors.Is(err, errFolderTreeTruncated) {
		return nil, err
	}
	sort.Slice(folders, func(i, j int) bool { return folders[i].Name < folders[j].Name })
	names := make(map[string]string, len(folders))
	for _, f := range folders {
		names[SynologyFolderExternalID(f.ID)] = f.Name
	}
	s.mu.Lock()
	s.folderNames = names
	s.mu.Unlock()
	return folders, nil
}

// errFolderTreeTruncated: the walk stopped at synologyMaxFolders. A sync must
// not treat the folders past it as gone.
var errFolderTreeTruncated = errors.New("too many folders to list them all")

// folderTree lists the folders below parent (0: the whole Personal Space),
// breadth first. Past synologyMaxFolders it returns those found so far with
// errFolderTreeTruncated.
func (s *SynologyService) folderTree(c **synology.Client, parent int) ([]synology.Folder, error) {
	var all []synology.Folder
	seen := map[int]bool{parent: true}
	queue := []int{parent}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		children, err := pageSynology("folders under "+strconv.Itoa(id),
			synologyFolderPageSize, synologyMaxFolders/synologyFolderPageSize+1,
			func(offset, limit int) ([]synology.Folder, error) {
				return withRelogin(s, c, func(cl *synology.Client) ([]synology.Folder, error) {
					return cl.ListFolders(offset, limit, id)
				})
			})
		if err != nil {
			return nil, err
		}
		for _, f := range children {
			// DSM lists the root as its own parent
			if f.ID == 0 || f.ID == f.Parent || seen[f.ID] {
				continue
			}
			seen[f.ID] = true
			if len(all) >= synologyMaxFolders {
				log.Printf("synology: folder walk stopped at %d folders; the rest is not listed", synologyMaxFolders)
				return all, errFolderTreeTruncated
			}
			all = append(all, f)
			queue = append(queue, f.ID)
		}
	}
	return all, nil
}

func (s *SynologyService) ListAlbums() ([]synology.Album, error) {
	c, err := s.ensureClient("", false)
	if err != nil {
		return nil, err
	}

	albums, err := pageSynology("owned albums", synologyAlbumPageSize, synologyMaxAlbumPages,
		func(offset, limit int) ([]synology.Album, error) {
			gen := s.loginGeneration()
			page, err := c.ListAlbums(offset, limit)
			if s.isAuthExpired(err) {
				fresh, reErr := s.relogin(gen)
				if reErr != nil {
					return nil, errors.New("authentication expired and re-login failed: " + reErr.Error())
				}
				c = fresh
				page, err = c.ListAlbums(offset, limit)
			}
			return page, err
		})
	if err != nil {
		return nil, err
	}
	// An owned album shared out by link carries that link's passphrase. The
	// account reaches its own albums by id, so drop it: only albums shared
	// with this account need a passphrase.
	for i := range albums {
		albums[i].Passphrase = ""
	}

	albums = append(albums, s.listSharedAlbums(c, albums)...)

	return albums, nil
}

// listSharedAlbums returns the albums shared with the logged-in account that
// aren't already in owned. Best-effort: a DSM that doesn't serve
// SYNO.Foto.Sharing.Misc (or an account with nothing shared to it) must still
// get its owned albums, so a failure here is logged and swallowed rather than
// failing the whole listing. See issue #52.
func (s *SynologyService) listSharedAlbums(c *synology.Client, owned []synology.Album) []synology.Album {
	shared, err := pageSynology("shared albums", synologyAlbumPageSize, synologyMaxAlbumPages,
		func(offset, limit int) ([]synology.Album, error) {
			gen := s.loginGeneration()
			page, err := c.ListSharedWithMeAlbums(offset, limit)
			if s.isAuthExpired(err) {
				fresh, reErr := s.relogin(gen)
				if reErr != nil {
					return nil, errors.New("re-login failed: " + reErr.Error())
				}
				c = fresh
				page, err = c.ListSharedWithMeAlbums(offset, limit)
			}
			return page, err
		})
	if err != nil {
		log.Printf("synology: could not list shared albums (owned albums still listed): %v", err)
		return nil
	}

	seen := make(map[int]bool, len(owned))
	for _, a := range owned {
		seen[a.ID] = true
	}
	out := make([]synology.Album, 0, len(shared))
	for _, a := range shared {
		// An album shared back to its owner would otherwise appear twice.
		if a.ID == 0 || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		a.SharedWithMe = true
		out = append(out, a)
	}
	log.Printf("synology: %d album(s) shared with this account (%d owned)", len(out), len(owned))
	return out
}

// Source implements AlbumSource: the model.Source* constant this owns.
func (s *SynologyService) Source() string { return model.SourceSynologyPhotos }

// ListRemoteAlbums implements AlbumSource: the current Synology albums, used for
// a best-effort name refresh during sync.
func (s *SynologyService) ListRemoteAlbums() ([]RemoteAlbum, error) {
	albums, err := s.ListAlbums()
	if err != nil {
		return nil, err
	}
	out := make([]RemoteAlbum, 0, len(albums))
	for _, a := range albums {
		out = append(out, RemoteAlbum{
			ExternalID: strconv.Itoa(a.ID), Name: a.Name, Passphrase: a.Passphrase,
		})
	}
	return out, nil
}

// FetchAlbumAssets implements AlbumSource: pages through one Synology album,
// a folder with its subfolders, or the whole Personal Space (All Photos),
// backfills any missing resolutions (0x0 → decode a thumbnail), then maps each
// photo to a source-agnostic RemoteAsset.
func (s *SynologyService) FetchAlbumAssets(album model.Album) ([]RemoteAsset, error) {
	var ref synology.AlbumRef
	folderID := 0
	switch album.Kind {
	case model.AlbumKindVirtual:
		if album.ExternalID != model.VirtualAll {
			return nil, fmt.Errorf("unknown virtual album: %q", album.ExternalID)
		}
	case model.AlbumKindFolder:
		id, ok := parseSynologyFolderExternalID(album.ExternalID)
		if !ok {
			return nil, fmt.Errorf("invalid folder id: %q", album.ExternalID)
		}
		folderID = id
	default:
		albumID, err := strconv.Atoi(album.ExternalID)
		if err != nil {
			return nil, err
		}
		ref = synology.AlbumRef{ID: albumID, Passphrase: album.SharePassphrase}
	}
	c, err := s.ensureClient("", false)
	if err != nil {
		return nil, err
	}

	refs := []synology.AlbumRef{ref}
	if folderID != 0 {
		// Item listings don't descend into subfolders, so walk them here
		sub, err := s.folderTree(&c, folderID)
		if err != nil {
			return nil, err
		}
		refs = []synology.AlbumRef{{FolderID: folderID}}
		for _, f := range sub {
			refs = append(refs, synology.AlbumRef{FolderID: f.ID})
		}
	}

	var photos []synology.Item
	for _, r := range refs {
		batch, err := pageSynology("album "+album.ExternalID+" photos",
			synologyPhotoPageSize, synologyMaxAlbumPhotos/synologyPhotoPageSize,
			func(offset, limit int) ([]synology.Item, error) {
				return withRelogin(s, &c, func(cl *synology.Client) ([]synology.Item, error) {
					return cl.ListPhotos(offset, limit, r)
				})
			})
		if err != nil {
			return nil, err
		}
		photos = append(photos, batch...)
	}

	// Synology omits resolution for some items (reported as 0x0), which
	// determineOrientation would misclassify as landscape. Recover the real
	// orientation by decoding a thumbnail. Runs outside any DB transaction.
	// A folder's thumbnails need no ref: only an album's do.
	s.backfillMissingResolutions(c, photos, ref)

	out := make([]RemoteAsset, 0, len(photos))
	for _, p := range photos {
		pw, ph := p.Additional.Resolution.Width, p.Additional.Resolution.Height
		thumbKey := thumbnailKey(p)
		var photoTaken *time.Time
		if p.Time > 0 {
			t := time.Unix(p.Time, 0)
			photoTaken = &t
		}
		out = append(out, RemoteAsset{
			ExternalID:   strconv.Itoa(p.ID),
			FilePath:     p.Filename,
			Width:        pw,
			Height:       ph,
			Orientation:  determineOrientation(pw, ph, ""),
			ThumbnailKey: thumbKey,
			PhotoTakenAt: photoTaken,
		})
	}
	return out, nil
}

// ImportPhotos syncs every sync-enabled Synology album into the DB via the
// shared album-sync engine: image rows (deduped by external_id) plus (asset,
// album) memberships, pruning stale memberships and orphaned image rows.
func (s *SynologyService) ImportPhotos() error {
	if _, err := s.ensureClient("", false); err != nil {
		return err
	}
	_, err := SyncAlbumSource(s.db, s)
	return err
}

// thumbnailKey returns the cache key to request an item's thumbnail with. DSM
// reports the real key in thumbnail.cache_key; the per-size fields hold only a
// status such as "ready" and are used only when cache_key is absent.
func thumbnailKey(p synology.Item) string {
	t := p.Additional.Thumbnail
	if t.CacheKey != "" {
		return t.CacheKey
	}
	if t.XL != "" {
		return t.XL
	}
	return t.M
}

// resolvePhotoDimensions decodes a thumbnail to recover an image's dimensions
// when Synology's list response omits the resolution. A thumbnail preserves the
// aspect ratio, so this yields the correct orientation (the returned size is the
// thumbnail's, which is all determineOrientation needs). DecodeConfig reads only
// the header, so it stays cheap. The returned client is the one to keep using:
// c itself, or the fresh one a re-login produced.
func (s *SynologyService) resolvePhotoDimensions(c *synology.Client, id int, thumbKey string, album synology.AlbumRef) (int, int, *synology.Client, error) {
	if thumbKey == "" {
		return 0, 0, c, errors.New("no thumbnail key")
	}
	gen := s.loginGeneration()
	data, err := c.GetPhoto(id, thumbKey, "large", album, c.SynoToken)
	if s.isAuthExpired(err) {
		fresh, reErr := s.relogin(gen)
		if reErr != nil {
			return 0, 0, c, reErr
		}
		c = fresh
		data, err = c.GetPhoto(id, thumbKey, "large", album, c.SynoToken)
	}
	if err != nil {
		return 0, 0, c, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, c, err
	}
	return cfg.Width, cfg.Height, c, nil
}

// backfillMissingResolutions fills width/height for photos Synology returned
// without a resolution (0x0) by decoding a thumbnail, mutating photos in place.
// Runs outside any DB transaction (network I/O). Photos a previous sync already
// resolved are skipped, so it's a one-time cost per photo.
func (s *SynologyService) backfillMissingResolutions(c *synology.Client, photos []synology.Item, album synology.AlbumRef) {
	var needIDs []int
	for _, p := range photos {
		if p.Additional.Resolution.Width <= 0 || p.Additional.Resolution.Height <= 0 {
			needIDs = append(needIDs, p.ID)
		}
	}
	if len(needIDs) == 0 {
		return
	}
	// Skip ones a previous sync already resolved (real dims stored). Match on
	// external_id (the synology id as a string), which the shared sync engine
	// populates.
	needExtIDs := make([]string, len(needIDs))
	for i, id := range needIDs {
		needExtIDs[i] = strconv.Itoa(id)
	}
	var resolvedExtIDs []string
	s.scope().where(s.db.Model(&model.Image{})).
		Where("external_id IN ? AND width > 0 AND height > 0", needExtIDs).
		Pluck("external_id", &resolvedExtIDs)
	resolved := make(map[int]bool, len(resolvedExtIDs))
	for _, ext := range resolvedExtIDs {
		if n, err := strconv.Atoi(ext); err == nil {
			resolved[n] = true
		}
	}
	for i := range photos {
		p := &photos[i]
		if p.Additional.Resolution.Width > 0 && p.Additional.Resolution.Height > 0 {
			continue
		}
		if resolved[p.ID] {
			continue
		}
		// Keep whatever client the lookup ended on, so one expired session
		// costs one re-login, not one per remaining photo.
		w, h, fresh, err := s.resolvePhotoDimensions(c, p.ID, thumbnailKey(*p), album)
		c = fresh
		if err != nil || w <= 0 || h <= 0 {
			log.Printf("synology: could not decode dimensions for photo %d: %v", p.ID, err)
			continue
		}
		p.Additional.Resolution.Width = w
		p.Additional.Resolution.Height = h
		// Persist onto an existing row too: the shared upsert engine only inserts
		// new rows, so without this a previously-imported 0x0 row would never
		// self-correct (and we'd re-decode it every sync).
		if e := s.scope().where(s.db.Model(&model.Image{})).
			Where("external_id = ? AND (width <= 0 OR height <= 0)", strconv.Itoa(p.ID)).
			Updates(map[string]interface{}{
				"width":       w,
				"height":      h,
				"orientation": determineOrientation(w, h, ""),
			}).Error; e != nil {
			log.Printf("synology: update dims for existing photo %d: %v", p.ID, e)
		}
	}
}

// SetSyncAlbums defines what to sync: the given albums and folders (by
// external id, a folder's prefixed "folder:"), plus All Photos when all is
// set. Every other album row is disabled. Persists the selection only — the
// import is triggered explicitly (manual Sync) or by the auto-sync scheduler,
// not on every album toggle.
func (s *SynologyService) SetSyncAlbums(ids []string, all bool) error {
	desired := map[string]model.Album{}
	add := func(ext, kind string) {
		desired[ext] = model.Album{
			Source: s.Source(), ConnectionID: s.scope().connectionRef(), ExternalID: ext,
			Kind: kind, SyncEnabled: true,
		}
	}
	var albumIDs, folderIDs []string
	for _, id := range ids {
		switch {
		case id == "":
		case strings.HasPrefix(id, synologyFolderPrefix):
			if _, ok := parseSynologyFolderExternalID(id); !ok {
				return fmt.Errorf("invalid folder id: %q", id)
			}
			folderIDs = append(folderIDs, id)
			add(id, model.AlbumKindFolder)
		default:
			if _, err := strconv.Atoi(id); err != nil {
				return fmt.Errorf("invalid album id: %q", id)
			}
			albumIDs = append(albumIDs, id)
			add(id, model.AlbumKindReal)
		}
	}
	if all {
		add(model.VirtualAll, model.AlbumKindVirtual)
		a := desired[model.VirtualAll]
		a.Name = "All Photos"
		desired[model.VirtualAll] = a
	}

	// Names (and shared albums' passphrases) come from the NAS. When it can't
	// be reached, stored ones are kept and new rows are named by id.
	if len(albumIDs) > 0 {
		if albums, err := s.ListAlbums(); err == nil {
			for _, r := range albums {
				ext := strconv.Itoa(r.ID)
				if a, ok := desired[ext]; ok {
					a.Name, a.SharePassphrase = r.Name, r.Passphrase
					desired[ext] = a
				}
			}
		}
	}
	if len(folderIDs) > 0 {
		s.nameNewFolders(desired, folderIDs)
	}

	if err := applySyncSelection(s.db, s.scope(), desired); err != nil {
		return err
	}
	// Re-arm the scheduler: it only resets on a connection change, and the
	// picker writes album rows instead (issue #54).
	s.autoSync.TriggerReset()
	return nil
}

// nameNewFolders names the picked folders from the last folder listing
// (renames included); only a folder with no row and missing there costs a
// tree walk.
func (s *SynologyService) nameNewFolders(desired map[string]model.Album, folderIDs []string) {
	var stored []string
	s.scope().where(s.db.Model(&model.Album{})).Where("external_id IN ?", folderIDs).
		Pluck("external_id", &stored)
	have := make(map[string]bool, len(stored))
	for _, ext := range stored {
		have[ext] = true
	}
	lookup := func() (missing bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, ext := range folderIDs {
			if name, ok := s.folderNames[ext]; ok {
				a := desired[ext]
				a.Name = name
				desired[ext] = a
			} else if !have[ext] {
				missing = true
			}
		}
		return missing
	}
	if lookup() {
		if _, err := s.ListFolders(); err == nil {
			lookup()
		}
	}
}

// ClearPhotos deletes all Synology photos and their album memberships.
func (s *SynologyService) ClearPhotos() error {
	return clearSourcePhotos(s.db, s.scope())
}

// ClearAndResync runs an incremental resync from the configured albums. Despite
// the name (kept for the PhotoSyncBackend interface), it does NOT clear first —
// see resyncInternal.
func (s *SynologyService) ClearAndResync() error {
	// Run the resync in the background so the manual Sync request returns
	// promptly; the client polls sync-status to show progress.
	s.autoSync.SyncNowAsync()
	return nil
}

// IsSyncing reports whether a Synology sync is currently running.
func (s *SynologyService) IsSyncing() bool {
	return s.autoSync.IsRunning()
}

// LastSyncError reports the most recent sync run's failure ("" on success).
func (s *SynologyService) LastSyncError() string {
	return s.autoSync.LastError()
}

// resyncInternal runs an incremental sync (upsert + prune) via ImportPhotos. It
// deliberately does NOT clear first: the auto-sync scheduler fires this on every
// startup (lastSuccessAt is in-memory and resets to zero), and a blanket delete
// before a re-import that then fails would leave the gallery empty. Removed
// assets are pruned by the shared album-sync engine; the explicit Clear button
// (ClearPhotos) remains the only destructive path.
func (s *SynologyService) resyncInternal() error {
	return s.ImportPhotos()
}

// GetPhotoCount returns the number of Synology photos in the database
func (s *SynologyService) GetPhotoCount() (int64, error) {
	return sourcePhotoCount(s.db, s.scope())
}

// DownloadPhoto fetches the large thumbnail by ID (avoiding full download/EXIF issues)
func (s *SynologyService) DownloadPhoto(id int) ([]byte, error) {
	// Re-use GetPhoto logic which handles DB lookup, cache keys, and space
	return s.GetPhoto(id, "", "large")
}
