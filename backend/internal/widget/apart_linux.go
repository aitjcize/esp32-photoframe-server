package widget

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

const aclAttribute = "system.posix_acl_access"

// deny takes all rights to a folder from one user.
func deny(folder string, id uint32) error {
	info, err := os.Stat(folder)
	if err != nil {
		return err
	}
	list := make([]byte, 64<<10)
	n, err := syscall.Getxattr(folder, aclAttribute, list)
	if err != nil && !errors.Is(err, syscall.ENODATA) {
		return os.NewSyscallError("getxattr", err)
	}
	list, err = denying(list[:max(n, 0)], info.Mode(), id)
	if err != nil {
		return err
	}
	return os.NewSyscallError("setxattr", syscall.Setxattr(folder, aclAttribute, list, 0))
}

// startPlain starts a command that can't gain rights, such as with su.
func startPlain(cmd *exec.Cmd) error {
	done := make(chan error)
	go func() {
		// It holds for this thread and what it starts. Never unlocked, so the
		// thread ends here.
		runtime.LockOSThread()
		const noNewPrivileges = 38
		if _, _, err := syscall.RawSyscall6(syscall.SYS_PRCTL, noNewPrivileges, 1, 0, 0, 0, 0); err != 0 {
			done <- os.NewSyscallError("prctl", err)
			return
		}
		done <- cmd.Start()
	}()
	return <-done
}
