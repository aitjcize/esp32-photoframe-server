package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
)

// folderNAS is a Personal Space with folders /2023 (10) holding /2023/Trip
// (11), and /2024 (20). Each folder holds one photo; photo 500 sits in /2023
// and in album 5.
type folderNAS struct {
	*httptest.Server
	mu          sync.Mutex
	itemQueries []url.Values
	folderCalls int
	down        bool
}

func newFolderNAS(t *testing.T) *folderNAS {
	t.Helper()
	f := &folderNAS{}
	children := map[string]string{
		// DSM lists the root as its own parent; the walk must not loop on it
		"":   `[{"id":10,"name":"/2023","parent":1},{"id":20,"name":"/2024","parent":1},{"id":1,"name":"/","parent":1}]`,
		"10": `[{"id":11,"name":"/2023/Trip","parent":10}]`,
	}
	photo := func(id int) string {
		return fmt.Sprintf(`{"id":%d,"filename":"%d.jpg","type":"photo","additional":{"thumbnail":{"cache_key":"%d_1"},"resolution":{"width":800,"height":600}}}`, id, id, id)
	}
	items := map[string]string{"10": photo(500), "11": photo(511), "20": photo(520)}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if strings.Contains(r.URL.Path, "auth.cgi") {
			fmt.Fprint(w, `{"success":true,"data":{"sid":"sid-1","synotoken":"tok-1"}}`)
			return
		}
		q := r.URL.Query()
		switch q.Get("api") {
		case "SYNO.Foto.Browse.Album":
			fmt.Fprint(w, `{"success":true,"data":{"list":[{"id":5,"name":"Trip album"}]}}`)
		case "SYNO.Foto.Sharing.Misc":
			fmt.Fprint(w, `{"success":true,"data":{"list":[]}}`)
		case "SYNO.Foto.Browse.Folder":
			f.folderCalls++
			list := children[q.Get("id")]
			if list == "" || q.Get("offset") != "0" {
				list = "[]"
			}
			fmt.Fprintf(w, `{"success":true,"data":{"list":%s}}`, list)
		case "SYNO.Foto.Browse.Item":
			f.itemQueries = append(f.itemQueries, q)
			var list string
			switch {
			case q.Get("offset") != "0":
				list = ""
			case q.Has("album_id"):
				list = photo(500)
			case q.Has("folder_id"):
				list = items[q.Get("folder_id")]
			default: // the whole Personal Space
				list = photo(500) + "," + photo(511) + "," + photo(520)
			}
			fmt.Fprintf(w, `{"success":true,"data":{"list":[%s]}}`, list)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *folderNAS) folderListings() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.folderCalls
}

func (f *folderNAS) setDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

func (f *folderNAS) itemScopes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, q := range f.itemQueries {
		switch {
		case q.Has("album_id"):
			out = append(out, "album:"+q.Get("album_id"))
		case q.Has("folder_id"):
			out = append(out, "folder:"+q.Get("folder_id"))
		default:
			out = append(out, "all")
		}
	}
	return out
}

func assetIDs(assets []RemoteAsset) []string {
	out := make([]string, 0, len(assets))
	for _, a := range assets {
		out = append(out, a.ExternalID)
	}
	return out
}

func TestSynologyListFoldersWalksTheTree(t *testing.T) {
	nas := newFolderNAS(t)
	svc, _ := newSharedAlbumService(t, nas.URL)
	folders, err := svc.ListFolders()
	require.NoError(t, err)
	var names []string
	for _, f := range folders {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"/2023", "/2023/Trip", "/2024"}, names)
}

func TestSynologySetSyncAlbumsStoresFoldersAndAllPhotos(t *testing.T) {
	nas := newFolderNAS(t)
	svc, db := newSharedAlbumService(t, nas.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"5", "folder:10"}, true))

	byExt := map[string]model.Album{}
	var rows []model.Album
	require.NoError(t, db.Where("sync_enabled = ?", true).Find(&rows).Error)
	for _, a := range rows {
		byExt[a.ExternalID] = a
	}
	require.Len(t, byExt, 3)
	assert.Equal(t, model.AlbumKindReal, byExt["5"].Kind)
	assert.Equal(t, "Trip album", byExt["5"].Name)
	assert.Equal(t, model.AlbumKindFolder, byExt["folder:10"].Kind)
	assert.Equal(t, "/2023", byExt["folder:10"].Name)
	assert.Equal(t, model.AlbumKindVirtual, byExt[model.VirtualAll].Kind)
	assert.Equal(t, "All Photos", byExt[model.VirtualAll].Name)

	// Dropping All and the folder disables them
	require.NoError(t, svc.SetSyncAlbums([]string{"5"}, false))
	var enabled []string
	db.Model(&model.Album{}).Where("sync_enabled = ?", true).Pluck("external_id", &enabled)
	assert.Equal(t, []string{"5"}, enabled)
}

func TestSynologySetSyncAlbumsKeepsNamesWhenTheNASIsDown(t *testing.T) {
	nas := newFolderNAS(t)
	svc, db := newSharedAlbumService(t, nas.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10"}, false))
	svc.mu.Lock()
	svc.folderNames = nil // as after a restart
	svc.mu.Unlock()
	nas.setDown(true)
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10", "folder:20"}, false))

	var kept, added model.Album
	require.NoError(t, db.Where("external_id = ?", "folder:10").First(&kept).Error)
	require.NoError(t, db.Where("external_id = ?", "folder:20").First(&added).Error)
	assert.Equal(t, "/2023", kept.Name)
	assert.Equal(t, "folder:20", added.Name, "a new folder is named by its id until the NAS answers")
}

func TestSynologySetSyncAlbumsRejectsMalformedIDs(t *testing.T) {
	nas := newFolderNAS(t)
	svc, _ := newSharedAlbumService(t, nas.URL)
	for _, id := range []string{"folder:", "folder:x", "folder:-3", "Trip"} {
		assert.Error(t, svc.SetSyncAlbums([]string{id}, false), id)
	}
}

func TestSynologyFolderSyncIncludesSubfolders(t *testing.T) {
	nas := newFolderNAS(t)
	svc, _ := newSharedAlbumService(t, nas.URL)
	assets, err := svc.FetchAlbumAssets(model.Album{ExternalID: "folder:10", Kind: model.AlbumKindFolder})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"500", "511"}, assetIDs(assets))
	assert.Equal(t, []string{"folder:10", "folder:11"}, nas.itemScopes())
}

func TestSynologyAllPhotosListsThePersonalSpace(t *testing.T) {
	nas := newFolderNAS(t)
	svc, _ := newSharedAlbumService(t, nas.URL)
	assets, err := svc.FetchAlbumAssets(model.Album{ExternalID: model.VirtualAll, Kind: model.AlbumKindVirtual})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"500", "511", "520"}, assetIDs(assets))
	assert.Equal(t, []string{"all"}, nas.itemScopes())

	for _, bad := range []model.Album{
		{ExternalID: model.VirtualFavorites, Kind: model.AlbumKindVirtual},
		{ExternalID: "folder:x", Kind: model.AlbumKindFolder},
	} {
		_, err := svc.FetchAlbumAssets(bad)
		assert.Error(t, err, bad.ExternalID)
	}
}

// A photo in a folder and an album is one image in both; thumbnails go
// through the album, and a folder-only photo needs no ref.
func TestSynologyImportOfFoldersAndAlbumsSharesImages(t *testing.T) {
	nas := newFolderNAS(t)
	svc, db := newSharedAlbumService(t, nas.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"5", "folder:10"}, false))
	_, err := SyncAlbumSource(db, svc)
	require.NoError(t, err)

	var imgs []model.Image
	require.NoError(t, db.Order("external_id").Find(&imgs).Error)
	require.Len(t, imgs, 2)
	assert.Equal(t, []string{"500", "511"}, []string{imgs[0].ExternalID, imgs[1].ExternalID})

	var memberships int64
	db.Model(&model.ImageAlbumMembership{}).Where("image_id = ?", imgs[0].ID).Count(&memberships)
	assert.EqualValues(t, 2, memberships)

	assert.Equal(t, 5, svc.albumRefForImage(imgs[0].ID).ID)
	assert.Zero(t, svc.albumRefForImage(imgs[1].ID), "a folder id is not an album id")
}

// A failed write leaves the old selection, and its photos, whole.
func TestSynologySetSyncAlbumsRollsBackAFailedWrite(t *testing.T) {
	nas := newFolderNAS(t)
	svc, db := newSharedAlbumService(t, nas.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10"}, false))
	_, err := SyncAlbumSource(db, svc)
	require.NoError(t, err)

	boom := errors.New("disk full")
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("fail_album", func(tx *gorm.DB) {
		if a, ok := tx.Statement.Dest.(*model.Album); ok && a.ExternalID == "folder:20" {
			tx.AddError(boom)
		}
	}))
	assert.ErrorIs(t, svc.SetSyncAlbums([]string{"folder:20"}, false), boom)

	var enabled []string
	db.Model(&model.Album{}).Where("sync_enabled = ?", true).Pluck("external_id", &enabled)
	assert.Equal(t, []string{"folder:10"}, enabled)
	var images int64
	db.Model(&model.Image{}).Count(&images)
	assert.EqualValues(t, 2, images)
}

// Saving reuses the picker's folder listing: the tree is walked again only
// for a folder that listing didn't name.
func TestSynologySetSyncAlbumsReusesTheFolderListing(t *testing.T) {
	nas := newFolderNAS(t)
	svc, db := newSharedAlbumService(t, nas.URL)
	_, err := svc.ListFolders()
	require.NoError(t, err)
	walked := nas.folderListings()

	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10"}, false))
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10", "5"}, false))
	assert.Equal(t, walked, nas.folderListings(), "no walk for listed or stored folders")
	var a model.Album
	require.NoError(t, db.Where("external_id = ?", "folder:10").First(&a).Error)
	assert.Equal(t, "/2023", a.Name)

	// A folder the listing didn't have (made since) walks once more
	svc.mu.Lock()
	delete(svc.folderNames, "folder:20")
	svc.mu.Unlock()
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10", "folder:20"}, false))
	assert.Greater(t, nas.folderListings(), walked)
	var added model.Album
	require.NoError(t, db.Where("external_id = ?", "folder:20").First(&added).Error)
	assert.Equal(t, "/2024", added.Name)
}

// Past the folder cap a sync fails instead of dropping the photos of the
// folders it didn't reach; the picker still lists those it found.
func TestSynologyTruncatedFolderTreeFailsTheSync(t *testing.T) {
	old := synologyMaxFolders
	synologyMaxFolders = 1
	t.Cleanup(func() { synologyMaxFolders = old })

	nas := newFolderNAS(t)
	svc, _ := newSharedAlbumService(t, nas.URL)
	_, err := svc.FetchAlbumAssets(model.Album{ExternalID: "folder:10", Kind: model.AlbumKindFolder})
	assert.NoError(t, err, "/2023 has one subfolder, within the cap")

	synologyMaxFolders = 0
	_, err = svc.FetchAlbumAssets(model.Album{ExternalID: "folder:10", Kind: model.AlbumKindFolder})
	assert.ErrorIs(t, err, errFolderTreeTruncated)

	synologyMaxFolders = 2
	folders, err := svc.ListFolders()
	require.NoError(t, err)
	assert.Len(t, folders, 2)
}

// A fresh listing renames a stored folder; without one the name stays.
func TestSynologySetSyncAlbumsRenamesStoredFolders(t *testing.T) {
	nas := newFolderNAS(t)
	svc, db := newSharedAlbumService(t, nas.URL)
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10"}, false))
	require.NoError(t, db.Model(&model.Album{}).Where("external_id = ?", "folder:10").
		Update("name", "folder:10").Error) // saved while the NAS was down

	svc.mu.Lock()
	svc.folderNames = nil
	svc.mu.Unlock()
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10"}, false))
	var a model.Album
	require.NoError(t, db.Where("external_id = ?", "folder:10").First(&a).Error)
	assert.Equal(t, "folder:10", a.Name, "a stored folder costs no walk")

	_, err := svc.ListFolders()
	require.NoError(t, err)
	require.NoError(t, svc.SetSyncAlbums([]string{"folder:10"}, false))
	var renamed model.Album
	require.NoError(t, db.Where("external_id = ?", "folder:10").First(&renamed).Error)
	assert.Equal(t, "/2023", renamed.Name)
}
