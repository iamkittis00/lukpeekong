package install

import "path/filepath"

const (
	VersionID   = "lukpeekong-1.21.1"
	ProfileKey  = "lukpeekong"
	DisplayName = "ลูกพี่ก้อง"
)

type Paths struct {
	MinecraftDir string
	PackDir      string
	PackModsDir  string
}

func NewPaths(minecraftDir string) Paths {
	packDir := filepath.Join(minecraftDir, "lukpeekong")
	return Paths{
		MinecraftDir: minecraftDir,
		PackDir:      packDir,
		PackModsDir:  filepath.Join(packDir, "packmods"),
	}
}
