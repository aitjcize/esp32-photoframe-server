package widget

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWaysToStartChrome(t *testing.T) {
	assert.Equal(t, []way{{apart: true, sandbox: true}, {apart: true}, {}}, ways("linux", 0))
	assert.Equal(t, []way{{}}, ways("linux", 1000), "only root can become another user")
	assert.Equal(t, []way{{}}, ways("darwin", 0))
}

func TestChromesArguments(t *testing.T) {
	with := arguments(way{apart: true, sandbox: true}, "/x")
	without := arguments(way{}, "/x")
	assert.NotContains(t, with, "--no-sandbox")
	assert.Contains(t, without, "--no-sandbox")
	for _, all := range [][]string{with, without} {
		joined := strings.Join(all, "\n")
		assert.Contains(t, all, "--remote-debugging-pipe")
		assert.NotContains(t, joined, "--remote-debugging-port")
		assert.Contains(t, all, "--user-data-dir=/x/profile")
		assert.Contains(t, all, "--proxy-server=127.0.0.1:9")
		assert.Contains(t, all, "--host-resolver-rules=MAP * ~NOTFOUND")
	}
}

func TestPipeEndsMessagesWithZero(t *testing.T) {
	var out bytes.Buffer
	p := pipe{bufio.NewReader(strings.NewReader("{\"id\":1}\x00{\"id\":2}\x00{\"cut")), &out}
	require.NoError(t, p.Send([]byte(`{"a":1}`)))
	require.NoError(t, p.Send([]byte(`{}`)))
	assert.Equal(t, "{\"a\":1}\x00{}\x00", out.String())
	for _, want := range []string{`{"id":1}`, `{"id":2}`} {
		got, err := p.Read()
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
	}
	_, err := p.Read()
	assert.Error(t, err, "half a message")
}

func acl(entries ...aclEntry) []byte {
	out := binary.LittleEndian.AppendUint32(nil, aclVersion)
	for _, e := range entries {
		out = binary.LittleEndian.AppendUint16(out, e.Tag)
		out = binary.LittleEndian.AppendUint16(out, e.Rights)
		out = binary.LittleEndian.AppendUint32(out, e.ID)
	}
	return out
}

func TestDenyingLeavesOthersTheirRights(t *testing.T) {
	const none = aclNobodyID
	got, err := denying(nil, fs.ModeDir|0o755, 700)
	require.NoError(t, err)
	want := acl(aclEntry{aclOwner, 7, none}, aclEntry{aclUser, 0, 700}, aclEntry{aclGroup, 5, none}, aclEntry{aclMask, 5, none}, aclEntry{aclOther, 5, none})
	assert.Equal(t, want, got)
	again, err := denying(got, fs.ModeDir|0o755, 700)
	require.NoError(t, err)
	assert.Equal(t, want, again, "once is enough")

	// One that has rights for others, and had some for this one
	got, err = denying(acl(aclEntry{aclOwner, 7, none}, aclEntry{aclUser, 7, 700}, aclEntry{aclUser, 5, 900}, aclEntry{aclGroup, 5, none},
		aclEntry{0x08, 7, 50}, aclEntry{aclMask, 7, none}, aclEntry{aclOther, 0, none}), fs.ModeDir|0o770, 700)
	require.NoError(t, err)
	assert.Equal(t, acl(aclEntry{aclOwner, 7, none}, aclEntry{aclUser, 0, 700}, aclEntry{aclUser, 5, 900}, aclEntry{aclGroup, 5, none},
		aclEntry{0x08, 7, 50}, aclEntry{aclMask, 7, none}, aclEntry{aclOther, 0, none}), got)

	_, err = denying([]byte{9, 0, 0, 0}, 0o755, 700)
	assert.Error(t, err)
	_, err = denying([]byte{2, 0, 0, 0, 1}, 0o755, 700)
	assert.Error(t, err)
}

func TestFoldersOfFollowsLinks(t *testing.T) {
	at, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for _, name := range []string{"data", "disk", "disk/photos", "db", "other"} {
		require.NoError(t, os.Mkdir(filepath.Join(at, name), 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(at, "db", "real.db"), nil, 0o600))
	link := func(to, name string) { require.NoError(t, os.Symlink(filepath.Join(at, to), filepath.Join(at, name))) }
	link("db/real.db", "data/photoframe.db")
	link("disk/photos", "data/photos")
	link("gone", "data/broken")
	link("data", "short")
	got, err := foldersOf([]string{filepath.Join(at, "short"), filepath.Join(at, "data", "photoframe.db")})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{filepath.Join(at, "data"), filepath.Join(at, "db"), filepath.Join(at, "disk", "photos")}, got)

	for _, private := range [][]string{nil, {""}, {filepath.Join(at, "gone")}} {
		_, err := foldersOf(private)
		assert.Error(t, err, "%q: nothing to keep it from isn't safe", private)
	}
}

// A number is not used to end a process once it may be another's.
func TestChromeIsKilledOnlyWhileItIsThere(t *testing.T) {
	other := exec.Command("sleep", "60")
	other.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	require.NoError(t, other.Start())
	defer func() { _ = other.Process.Kill() }()
	done := make(chan error, 1)
	go func() { done <- other.Wait() }()
	c := &chrome{pid: other.Process.Pid, ended: make(chan struct{}), files: filepath.Join(t.TempDir(), "x")}
	close(c.ended)
	c.remove()
	select {
	case <-done:
		t.Fatal("it was killed")
	case <-time.After(300 * time.Millisecond):
	}
	c.ended = make(chan struct{})
	c.remove()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it is still there")
	}
}

// Where the browser could get at the server's data, others' widgets are left
// out, and ours are drawn as ever.
func TestOthersAreNotDrawnUnguarded(t *testing.T) {
	t.Parallel()
	p := painter(t)
	p.Unguarded = false
	s := scene(LayoutPanel, 800, 480, Item{Zone: ZoneStart, Widget: Find(Date)}, Item{Zone: ZoneBody, Widget: custom("Hello")})
	paint(t, p, s)
	p.browser.chrome.open = fmt.Errorf("every user can read /data")
	res := paint(t, p, s)
	assert.NoError(t, res.Items[0].Err)
	assert.Equal(t, "Thu, Dec 31", res.Items[0].Text)
	assert.ErrorContains(t, res.Items[1].Err, "every user can read /data")
	assert.Empty(t, res.Items[1].Text)
	p.browser.chrome.open = nil
	res = paint(t, p, s)
	assert.NoError(t, res.Items[1].Err)
	assert.Equal(t, "Hello", res.Items[1].Text)
}

// Chrome may not start where it can't make a folder for its crash reports.
func TestChromeHasAFolderForItsSettings(t *testing.T) {
	all := []string{"HOME=/", "TMPDIR=/t", "USER=me", "XDG_CONFIG_HOME=/c", "XDG_CACHE_HOME=/k", "JWT_SECRET=secret"}
	assert.Equal(t, []string{"HOME=/", "TMPDIR=/t", "USER=me", "XDG_CACHE_HOME=/k", "XDG_CONFIG_HOME=/x"}, surroundings(way{}, all, "/x"))
	assert.Equal(t, []string{"HOME=/x", "TMPDIR=/x"}, surroundings(way{apart: true}, all, "/x"))
}

// In a container, as root: scripts/browser/test.sh. ISOLATION is what there
// has to be: sandbox, user or none.
func TestChromeIsKeptApart(t *testing.T) {
	want := os.Getenv("ISOLATION")
	if want == "" {
		t.Skip("ISOLATION not set")
	}
	data := filepath.Join(t.TempDir(), "data")
	require.NoError(t, os.MkdirAll(data, 0o755))
	for at := data; at != "/"; at = filepath.Dir(at) {
		if info, err := os.Stat(at); err == nil && info.Mode().Perm()&0o005 == 0 {
			require.NoError(t, os.Chmod(at, 0o755)) // For only the folder itself to keep it out
		}
	}
	// The database is on another disk
	disk := filepath.Join(filepath.Dir(data), "disk")
	require.NoError(t, os.MkdirAll(disk, 0o755))
	linked := filepath.Join(disk, "photoframe.db")
	require.NoError(t, os.WriteFile(linked, []byte("secret"), 0o644))
	require.NoError(t, os.Symlink(linked, filepath.Join(data, "photoframe.db")))
	secret := filepath.Join(data, "photo.jpg")
	require.NoError(t, os.WriteFile(secret, []byte("secret"), 0o644))

	p := NewPainter(data, filepath.Join(data, "photoframe.db"))
	defer p.Close()
	s := scene(LayoutPanel, 800, 480, Item{Zone: ZoneStart, Widget: Find(Date)}, Item{Zone: ZoneBody, Widget: custom("Hello")})
	res := paint(t, p, s)
	require.NoError(t, res.Items[0].Err)
	assert.Equal(t, "Thu, Dec 31", res.Items[0].Text)
	c := p.browser.chrome
	assert.Equal(t, map[string]way{"sandbox": {true, true}, "user": {apart: true}, "none": {}}[want], c.way)
	if want == "none" {
		assert.ErrorContains(t, res.Items[1].Err, "can't keep other people's widgets from its data")
		return
	}
	require.NoError(t, res.Items[1].Err)
	assert.Equal(t, "Hello", res.Items[1].Text)

	read := func(id uint32, file string) error {
		cmd := exec.Command("/bin/cat", file)
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: id, Gid: id}}
		return cmd.Run()
	}
	assert.Error(t, read(strangerID, secret), "Chrome's user")
	assert.Error(t, read(strangerID, linked), "where the link leads")
	assert.NoError(t, read(1234, secret), "others could before")
	assert.Error(t, read(strangerID, fmt.Sprintf("/proc/%d/environ", os.Getpid())), "the server's tokens")

	all, err := filepath.Glob("/proc/[0-9]*/status")
	require.NoError(t, err)
	found := 0
	for _, file := range all {
		raw, err := os.ReadFile(file)
		if err != nil || !strings.Contains(strings.ToLower(string(raw[:min(30, len(raw))])), "chrom") {
			continue
		}
		status := strings.ReplaceAll(string(raw), "\t", " ")
		if strings.Contains(status, "State: Z") {
			continue
		}
		found++
		id := fmt.Sprintf("%d", strangerID)
		assert.Contains(t, status, "Uid: "+strings.Join([]string{id, id, id, id}, " "))
		assert.NotRegexp(t, `Groups: \d`, strings.ReplaceAll(status, "Groups: "+id, ""))
		assert.Contains(t, status, "NoNewPrivs: 1")
	}
	assert.Greater(t, found, 2, "Chrome's processes")

	// Its sandbox isn't tried again where there is none
	assert.Equal(t, want == "user", p.browser.noSandbox)

	// A folder that can't be closed
	p.Close()
	p.browser.private = []string{"/"}
	res = paint(t, p, s)
	assert.NoError(t, res.Items[0].Err)
	assert.Error(t, res.Items[1].Err)
}
