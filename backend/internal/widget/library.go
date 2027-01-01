package widget

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Where an installed widget is from.
const (
	FromZip    = "zip"
	FromGitHub = "github"
	FromCopy   = "copy"   // of another one here
	FromFolder = "folder" // Put there by hand
	FromAgent  = "agent"  // sent by an AI agent
)

// Local is the author of widgets that exist on one server only.
const Local = "local"

// MaxZip bounds a zip with a widget.
const MaxZip = 2 << 20

// maxInstalled bounds the widgets somebody can add: each page reads them.
const maxInstalled = 200

// The files a widget has. Nothing else is taken from a zip or a repo.
var (
	neededFiles = []string{"widget.yaml", "widget.html", "sample.json"}
	otherFiles  = []string{"LICENSE", "README.md"}
)

// FileNames are those of the files a widget can have.
func FileNames() []string { return slices.Concat(neededFiles, otherFiles) }

// originFile is next to them once it is installed.
const originFile = ".origin.json"

// Errors of a widget that can't be installed, apart from mistakes in it.
var (
	ErrReserved  = errors.New("widgets called core/… come with the server; use your own name or local/…")
	ErrInstalled = errors.New("a widget of that name is installed already")
	ErrNoWidget  = errors.New("there is no such widget")
	ErrTooMany   = fmt.Errorf("there are %d widgets already; remove one first", maxInstalled)
)

// Origin is where an installed widget is from.
type Origin struct {
	From string `json:"from"`
	// Of is the widget it is a copy of
	Of string `json:"of,omitempty"`
	// Of GitHub: the repo as owner/name, the branch if it was named, the folder
	// and the exact commit
	Repo   string    `json:"repo,omitempty"`
	Ref    string    `json:"ref,omitempty"`
	Folder string    `json:"folder,omitempty"`
	Commit string    `json:"commit,omitempty"`
	At     time.Time `json:"at,omitzero"`
}

// Files are a widget's, by name.
type Files map[string][]byte

// Open makes them a folder.
func (f Files) Open(name string) (fs.File, error) {
	raw, ok := f[name]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return openFile{bytes.NewReader(raw), name}, nil
}

type openFile struct {
	*bytes.Reader
	name string
}

func (o openFile) Close() error               { return nil }
func (o openFile) Stat() (fs.FileInfo, error) { return fileInfo{o}, nil }

type fileInfo struct{ of openFile }

func (i fileInfo) Name() string     { return i.of.name }
func (fileInfo) Mode() fs.FileMode  { return 0o444 }
func (fileInfo) ModTime() time.Time { return time.Time{} }
func (fileInfo) IsDir() bool        { return false }
func (fileInfo) Sys() any           { return nil }

// Size is that of the file, not of what is left to read.
func (i fileInfo) Size() int64 { return i.of.Reader.Size() }

// FilesIn takes the files of a widget from a folder, at most MaxFile of
// each and a bit more, for Load to refuse it.
func FilesIn(folder fs.FS) (Files, error) {
	files := Files{}
	for _, name := range FileNames() {
		f, err := folder.Open(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: not readable", name)
		}
		raw, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: not readable", name)
		}
		files[name] = raw
	}
	return files, nil
}

// FilesInZip takes them from a zip that has one widget, in a folder or not.
func FilesInZip(raw []byte) (Files, error) {
	if len(raw) > MaxZip {
		return nil, fmt.Errorf("the zip is larger than %d MB", MaxZip>>20)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, errors.New("this is not a zip file")
	}
	var found []string
	for _, f := range z.File {
		// What a Mac adds is there twice
		if path.Base(f.Name) == neededFiles[0] && !strings.HasPrefix(f.Name, "__MACOSX/") {
			found = append(found, path.Dir(f.Name))
		}
	}
	switch len(found) {
	case 0:
		return nil, errors.New("there is no widget in it: widget.yaml is missing")
	case 1:
	default:
		return nil, errors.New("there are several widgets in it; zip the folder of one")
	}
	folder, err := fs.Sub(z, found[0])
	if err != nil {
		return nil, errors.New("the name of its folder can't be used")
	}
	return FilesIn(folder)
}

// Zip packs them, in a folder called name.
func (f Files) Zip(name string) ([]byte, error) {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, file := range sortedKeys(f) {
		to, err := z.Create(name + "/" + file)
		if err == nil {
			_, err = to.Write(f[file])
		}
		if err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return out.Bytes(), err
}

// Installed is a widget somebody added.
type Installed struct {
	*Widget
	Origin Origin
}

// Library has the widgets added to this server, each in <folder>/author/name.
type Library struct {
	folder string
	change sync.Mutex // One at a time
	now    atomic.Pointer[shelf]
}

// shelf is what the library has. It is never changed, only replaced.
type shelf struct {
	widgets map[string]*Installed
	// broken are folders without a widget that can be drawn, and why
	broken map[string]string
}

// library is the one pages use, if there is one.
var library atomic.Pointer[Library]

// Use has pages use the widgets of a library too, or only ours with nil.
func Use(l *Library) { library.Store(l) }

// OriginOf is where a widget is from, nothing for ours.
func OriginOf(id string) Origin {
	if one := library.Load().Find(id); one != nil {
		return one.Origin
	}
	return Origin{}
}

// OpenLibrary reads the widgets in a folder, which is made with the first one.
func OpenLibrary(folder string) *Library {
	l := &Library{folder: folder}
	l.Reload()
	return l
}

// Reload reads them again: somebody can have changed a folder.
func (l *Library) Reload() {
	l.change.Lock()
	defer l.change.Unlock()
	l.reload()
}

func (l *Library) reload() {
	l.recover()
	next := &shelf{widgets: map[string]*Installed{}, broken: map[string]string{}}
	authors, _ := os.ReadDir(l.folder)
	for _, author := range authors {
		if strings.HasPrefix(author.Name(), ".") {
			continue // One being installed
		}
		names, _ := os.ReadDir(filepath.Join(l.folder, author.Name()))
		for _, name := range names {
			if strings.HasPrefix(name.Name(), ".") || !isFolder(filepath.Join(l.folder, author.Name(), name.Name())) {
				continue
			}
			id := author.Name() + "/" + name.Name()
			one, err := l.read(id)
			if err != nil {
				next.broken[id] = err.Error()
				if before := l.now.Load(); before == nil || before.broken[id] != err.Error() {
					log.Printf("widget %s can't be used: %v", id, err)
				}
				continue
			}
			next.widgets[id] = one
		}
	}
	l.now.Store(next)
}

// What an install works with, beside the widgets: no ID looks like these.
const (
	newPrefix = ".new-"
	oldPrefix = ".old-" // and the name, in its author's folder
)

// recover puts back what an install took away before a power cut, and clears
// what it left.
func (l *Library) recover() {
	left, _ := filepath.Glob(filepath.Join(l.folder, newPrefix+"*"))
	olds, _ := filepath.Glob(filepath.Join(l.folder, "*", oldPrefix+"*"))
	for _, old := range olds {
		author, name := filepath.Split(old)
		to := filepath.Join(author, strings.TrimPrefix(name, oldPrefix))
		if _, err := os.Lstat(to); err == nil {
			left = append(left, old)
		} else if err := os.Rename(old, to); err != nil {
			log.Printf("widget %s can't be put back: %v", to, err)
		}
	}
	for _, one := range left {
		_ = os.RemoveAll(one)
	}
}

// isFolder follows a link: somebody working on one may have it elsewhere.
func isFolder(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}

func (l *Library) read(id string) (*Installed, error) {
	files, err := FilesIn(os.DirFS(l.at(id)))
	if err != nil {
		return nil, err
	}
	w, err := Load(files)
	if err != nil {
		return nil, err
	}
	if w.ID != id {
		return nil, fmt.Errorf("widget.yaml: its id is %s, but the folder is %s", w.ID, id)
	}
	if w.reserved() {
		return nil, ErrReserved
	}
	one := &Installed{Widget: w, Origin: Origin{From: FromFolder}}
	if raw, err := os.ReadFile(filepath.Join(l.at(id), originFile)); err == nil {
		if err := json.Unmarshal(raw, &one.Origin); err != nil {
			one.Origin = Origin{From: FromFolder}
		}
	}
	return one, nil
}

func (l *Library) at(id string) string { return filepath.Join(l.folder, filepath.FromSlash(id)) }

// Find is the one of that id, or nil.
func (l *Library) Find(id string) *Installed {
	if l == nil {
		return nil
	}
	return l.now.Load().widgets[id]
}

// All are in the order of their names.
func (l *Library) All() []*Installed {
	if l == nil {
		return nil
	}
	widgets := l.now.Load().widgets
	out := make([]*Installed, 0, len(widgets))
	for _, id := range sortedKeys(widgets) {
		out = append(out, widgets[id])
	}
	slices.SortStableFunc(out, func(a, b *Installed) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// Broken are the folders that have no widget to use, and why.
func (l *Library) Broken() map[string]string {
	if l == nil {
		return nil
	}
	return l.now.Load().broken
}

// Check tells whether files are a widget that can be installed, and which.
func Check(files Files) (*Widget, error) {
	w, err := Load(files)
	if err != nil {
		return w, err
	}
	if w.reserved() {
		return w, ErrReserved
	}
	return w, nil
}

// Install adds a widget, or puts it in place of the one there with replace.
func (l *Library) Install(files Files, origin Origin, replace bool) (*Installed, error) {
	w, err := Check(files)
	if err != nil {
		return nil, err
	}
	l.change.Lock()
	defer l.change.Unlock()
	to := l.at(w.ID)
	_, missing := os.Lstat(to)
	there := missing == nil
	if there && !replace {
		return nil, ErrInstalled
	}
	now := l.now.Load()
	if !there && len(now.widgets)+len(now.broken) >= maxInstalled {
		return nil, ErrTooMany
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return nil, err
	}
	// Beside it first: after a power cut there is the old or the new one
	fresh, err := os.MkdirTemp(l.folder, newPrefix)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(fresh)
	said, err := json.Marshal(origin)
	if err != nil {
		return nil, err
	}
	for name, raw := range files {
		if !slices.Contains(FileNames(), name) {
			continue
		}
		if err := os.WriteFile(filepath.Join(fresh, name), raw, 0o644); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(fresh, originFile), said, 0o644); err != nil {
		return nil, err
	}
	if err := os.Chmod(fresh, 0o755); err != nil {
		return nil, err
	}
	if there {
		old := filepath.Join(filepath.Dir(to), oldPrefix+filepath.Base(to))
		if err := os.Rename(to, old); err != nil {
			return nil, err
		}
		defer os.RemoveAll(old)
		if err := os.Rename(fresh, to); err != nil {
			return nil, errors.Join(err, os.Rename(old, to))
		}
	} else if err := os.Rename(fresh, to); err != nil {
		return nil, err
	}
	l.reload()
	if one := l.Find(w.ID); one != nil {
		return one, nil
	}
	return nil, fmt.Errorf("it could not be read again: %s", l.Broken()[w.ID])
}

// Has tells whether one of that id is here, also a broken one.
func (l *Library) Has(id string) bool {
	now := l.now.Load()
	_, broken := now.broken[id]
	return broken || now.widgets[id] != nil
}

// Remove takes one away, also a broken one.
func (l *Library) Remove(id string) error {
	l.change.Lock()
	defer l.change.Unlock()
	if !l.Has(id) {
		return ErrNoWidget
	}
	// Of a link only that, not what somebody works on
	if err := os.RemoveAll(l.at(id)); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(l.at(id))) // Its author's last one
	l.reload()
	return nil
}

// FilesOf are those of a widget here, one of ours too.
func (l *Library) FilesOf(id string) (Files, error) {
	if slices.Contains(coreIDs, id) {
		folder, err := fs.Sub(coreFiles, id)
		if err != nil {
			return nil, err
		}
		return FilesIn(folder)
	}
	l.change.Lock()
	defer l.change.Unlock()
	if l.Find(id) == nil {
		return nil, ErrNoWidget
	}
	return FilesIn(os.DirFS(l.at(id)))
}

// Copied are the files of a widget here as the local one short, to change it.
// Lists show it as name, "" for that of the other.
func (l *Library) Copied(id, short, name string) (Files, Origin, error) {
	if id == Photo {
		return nil, Origin{}, fmt.Errorf("only %s can show photos", Photo)
	}
	files, err := l.FilesOf(id)
	if err != nil {
		return nil, Origin{}, err
	}
	copied := Local + "/" + short
	if !idPattern.MatchString(copied) {
		return nil, Origin{}, fmt.Errorf("%q: use small letters, digits and dashes", short)
	}
	// Only these lines, for the rest to stay as its author wrote it
	lines := [][2]string{{"id", copied}}
	if name = strings.TrimSpace(name); name != "" {
		quoted, err := json.Marshal(name) // Is YAML too
		if err != nil {
			return nil, Origin{}, err
		}
		lines = append(lines, [2]string{"name", string(quoted)})
	}
	for _, line := range lines {
		manifest, done := withLine(files["widget.yaml"], line[0], line[1])
		if !done {
			return nil, Origin{}, fmt.Errorf("widget.yaml: its %s is not on a line of its own", line[0])
		}
		files["widget.yaml"] = manifest
	}
	if _, err := Check(files); err != nil {
		return nil, Origin{}, err
	}
	return files, Origin{From: FromCopy, Of: id, At: time.Now().UTC().Truncate(time.Second)}, nil
}

// withLine has value for a key of the manifest itself.
func withLine(manifest []byte, key, value string) ([]byte, bool) {
	lines := strings.Split(string(manifest), "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, key+":") {
			lines[i] = key + ": " + value
			return []byte(strings.Join(lines, "\n")), true
		}
	}
	return nil, false
}
