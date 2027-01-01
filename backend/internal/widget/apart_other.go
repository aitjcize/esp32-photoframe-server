//go:build !linux

package widget

import (
	"errors"
	"os/exec"
)

func deny(string, uint32) error { return errors.ErrUnsupported }

func startPlain(cmd *exec.Cmd) error { return cmd.Start() }
