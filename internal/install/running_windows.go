//go:build windows

package install

import (
	"os/exec"
	"strings"
	"syscall"
)

const createNoWindow = 0x08000000

func detectLauncherRunning() bool {
	for _, name := range []string{"MinecraftLauncher.exe", "Minecraft.exe"} {
		cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq "+name, "/NH", "/FO", "CSV")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		if strings.Contains(strings.ToLower(string(out)), `"`+strings.ToLower(name)+`"`) {
			return true
		}
	}
	return false
}
