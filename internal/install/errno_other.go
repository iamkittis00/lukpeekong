//go:build !windows

package install

import (
	"errors"
	"syscall"
)

func classifyFS(err error) string {
	if errors.Is(err, syscall.ENOSPC) {
		return CodeDiskFull
	}
	return ""
}
