package synology

type BrowseItemResponse struct {
	Success bool `json:"success"`
	Data    struct {
		List []Item `json:"list"`
	} `json:"data"`
	Error struct {
		Code int `json:"code"`
	} `json:"error"`
}

type Item struct {
	ID          int    `json:"id"`
	Filename    string `json:"filename"`
	Filesize    int    `json:"filesize"`
	Time        int64  `json:"time"`
	IndexedTime int64  `json:"indexed_time"`
	OwnerUserID int    `json:"owner_user_id"`
	FolderID    int    `json:"folder_id"`
	Type        string `json:"type"` // "photo" or "video"
	Additional  struct {
		// Thumbnail: m/xl/sm are per-size status flags ("ready", "broken", ...),
		// not keys. The thumbnail is stored under UnitID, which differs from the
		// item ID for many newer items; CacheKey is "<unit_id>_<timestamp>".
		Thumbnail struct {
			M        string `json:"m"`
			XL       string `json:"xl"`
			S        string `json:"sm"`
			CacheKey string `json:"cache_key"`
			UnitID   int    `json:"unit_id"`
		} `json:"thumbnail"`
		Resolution struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"resolution"`
	} `json:"additional"`
}

type BrowseAlbumResponse struct {
	Success bool `json:"success"`
	Data    struct {
		List []Album `json:"list"`
	} `json:"data"`
	Error struct {
		Code int `json:"code"`
	} `json:"error"`
}

type Album struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // "folder" or "album"
	// Passphrase is returned for albums shared with the logged-in user and is
	// required to browse them; empty for albums the user owns.
	Passphrase string `json:"passphrase"`
	// SharedWithMe is set by the server (not DSM) so the UI can tell an album
	// someone shared with this account from one it owns — the two can have
	// the same name.
	SharedWithMe bool `json:"shared_with_me"`
}

// AlbumRef identifies an album to browse: its numeric id plus, for albums
// shared with the logged-in user, the passphrase that grants access. FolderID
// instead scopes to one Personal Space folder. The zero value means the whole
// Personal Space.
type AlbumRef struct {
	ID         int
	Passphrase string
	FolderID   int
}

type BrowseFolderResponse struct {
	Success bool `json:"success"`
	Data    struct {
		List []Folder `json:"list"`
	} `json:"data"`
	Error struct {
		Code int `json:"code"`
	} `json:"error"`
}

// Folder is a Personal Space folder. Name is its full path from the space
// root ("/2023/Trip").
type Folder struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Parent int    `json:"parent"`
}
