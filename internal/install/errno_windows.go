//go:build windows

package install

import (
	"errors"
	"syscall"
)

func classifyFS(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return ""
	}
	switch errno {
	case 32, 33, 5:
		return CodeFileLocked
	case 112, 39:
		return CodeDiskFull
	}
	return ""
}
