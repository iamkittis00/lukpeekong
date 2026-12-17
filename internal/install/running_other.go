//go:build !windows

package install

func detectLauncherRunning() bool {
	return false
}
