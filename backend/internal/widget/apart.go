package widget

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// strangerID is the user and group Chrome runs as next to a server that is
// root. Nobody has to create it, and it owns nothing but Chrome's own files.
// Below 65536, for containers that have no more.
const strangerID = 64321

// asStranger has a command run as that user, with none of the server's groups.
func asStranger(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true, Credential: &syscall.Credential{Uid: strangerID, Gid: strangerID},
	}
}

// keepOut has that user unable to get at the server's files and folders, and
// tells if it still can. Everybody else's rights stay as they are.
func keepOut(private []string) error {
	folders, err := foldersOf(private)
	if err != nil {
		return err
	}
	for _, folder := range folders {
		if outOfReach(folder) == nil {
			continue
		}
		// Chrome needs that one
		if in, err := filepath.Rel(folder, os.TempDir()); err == nil && in != ".." && !strings.HasPrefix(in, "../") {
			return fmt.Errorf("the server's data is in %s", folder)
		}
		denied := deny(folder, strangerID)
		if err := outOfReach(folder); err != nil {
			if denied != nil {
				return fmt.Errorf("%w, and that can't be changed: %v", err, denied)
			}
			return err
		}
	}
	return nil
}

// foldersOf are those the files and folders really are in. Links are followed,
// also those in a folder, such as to photos on another disk: keeping somebody
// from a link doesn't keep them from where it leads.
func foldersOf(private []string) ([]string, error) {
	var folders []string
	add := func(name string) error {
		real, err := filepath.EvalSymlinks(name)
		if err == nil {
			real, err = filepath.Abs(real)
		}
		if err != nil {
			return err
		}
		info, err := os.Stat(real)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			real = filepath.Dir(real)
		}
		if !slices.Contains(folders, real) {
			folders = append(folders, real)
		}
		return nil
	}
	for _, name := range private {
		if name == "" {
			return nil, fmt.Errorf("the server's folders are not known")
		}
		if err := add(name); err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(name)
		if err != nil {
			continue // A file
		}
		for _, entry := range entries {
			if entry.Type()&fs.ModeSymlink == 0 {
				continue
			}
			if err := add(filepath.Join(name, entry.Name())); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	if len(folders) == 0 {
		return nil, fmt.Errorf("the server's folders are not known")
	}
	return folders, nil
}

// outOfReach tries it as that user: some shells' own test for it looks at the
// mode only, not at access control lists.
func outOfReach(folder string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `[ "$(id -u)" = "$1" ] || exit 1
		if ls "$0" || cd "$0"; then echo open; else echo closed; fi 2>/dev/null | tail -n 1`, folder, strconv.Itoa(strangerID))
	cmd.Dir, cmd.Env = "/", []string{"PATH=" + os.Getenv("PATH")}
	cmd.WaitDelay = time.Second
	asStranger(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("could not check who can read %s: %w %s", folder, err, strings.TrimSpace(string(out)))
	}
	if strings.TrimSpace(string(out)) != "closed" {
		return fmt.Errorf("every user can read %s", folder)
	}
	return nil
}

// The parts of a POSIX access control list, as in linux/posix_acl.h
const (
	aclVersion  = 2
	aclOwner    = 0x01
	aclUser     = 0x02
	aclGroup    = 0x04
	aclMask     = 0x10
	aclOther    = 0x20
	aclNobodyID = 0xffffffff
)

type aclEntry struct {
	Tag, Rights uint16
	ID          uint32
}

// denying is a folder's access control list, or what its mode says without
// one, with no rights for this user.
func denying(list []byte, mode fs.FileMode, id uint32) ([]byte, error) {
	var entries []aclEntry
	if len(list) == 0 {
		rights := uint16(mode.Perm())
		entries = []aclEntry{
			{aclOwner, rights >> 6 & 7, aclNobodyID},
			{aclGroup, rights >> 3 & 7, aclNobodyID},
			// The most a named user can have: the group's, to change nothing
			{aclMask, rights >> 3 & 7, aclNobodyID},
			{aclOther, rights & 7, aclNobodyID},
		}
	} else {
		if len(list)%8 != 4 || binary.LittleEndian.Uint32(list) != aclVersion {
			return nil, fmt.Errorf("unknown access control list")
		}
		for at := 4; at < len(list); at += 8 {
			entries = append(entries, aclEntry{
				binary.LittleEndian.Uint16(list[at:]), binary.LittleEndian.Uint16(list[at+2:]), binary.LittleEndian.Uint32(list[at+4:]),
			})
		}
		if i := slices.IndexFunc(entries, func(e aclEntry) bool { return e.Tag == aclGroup }); i >= 0 &&
			!slices.ContainsFunc(entries, func(e aclEntry) bool { return e.Tag == aclMask }) {
			entries = append(entries, aclEntry{aclMask, entries[i].Rights, aclNobodyID})
		}
		entries = slices.DeleteFunc(entries, func(e aclEntry) bool { return e.Tag == aclUser && e.ID == id })
	}
	entries = append(entries, aclEntry{aclUser, 0, id})
	// The system takes them in this order only
	slices.SortFunc(entries, func(a, b aclEntry) int {
		return cmp.Or(cmp.Compare(a.Tag, b.Tag), cmp.Compare(a.ID, b.ID))
	})
	out := binary.LittleEndian.AppendUint32(nil, aclVersion)
	for _, e := range entries {
		out = binary.LittleEndian.AppendUint16(out, e.Tag)
		out = binary.LittleEndian.AppendUint16(out, e.Rights)
		out = binary.LittleEndian.AppendUint32(out, e.ID)
	}
	return out, nil
}
