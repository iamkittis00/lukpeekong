package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
)

type Side string

const (
	SideBoth   Side = "both"
	SideClient Side = "client"
	SideServer Side = "server"
)

type Server struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type File struct {
	Slug   string `json:"slug"`
	Path   string `json:"path"`
	URL    string `json:"url"`
	SHA512 string `json:"sha512"`
	Side   Side   `json:"side"`
	Size   int64  `json:"size"`
}

type Overrides struct {
	URL    string `json:"url"`
	SHA512 string `json:"sha512"`
	Size   int64  `json:"size"`
}

type Manifest struct {
	PackVersion         int       `json:"packVersion"`
	Minecraft           string    `json:"minecraft"`
	FabricLoader        string    `json:"fabricLoader"`
	InstallerMinVersion string    `json:"installerMinVersion"`
	InstallerURL        string    `json:"installerUrl"`
	Server              Server    `json:"server"`
	Files               []File    `json:"files"`
	Overrides           Overrides `json:"overrides"`
}

var sha512Hex = regexp.MustCompile(`^[0-9a-fA-F]{128}$`)

func Parse(r io.Reader) (*Manifest, error) {
	var m Manifest
	if err := json.NewDecoder(r).Decode(&m); err != nil {
		return nil, fmt.Errorf("อ่าน manifest ไม่ได้: %w", err)
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

func (m *Manifest) validate() error {
	if m.PackVersion < 1 {
		return errors.New("packVersion ต้องมากกว่า 0")
	}
	if m.Minecraft == "" {
		return errors.New("minecraft ว่าง")
	}
	for _, f := range m.Files {
		if err := f.validate(); err != nil {
			return fmt.Errorf("ไฟล์ %q: %w", f.Slug, err)
		}
	}
	if m.Overrides.URL != "" || m.Overrides.SHA512 != "" {
		if !strings.HasPrefix(m.Overrides.URL, "https://") {
			return errors.New("overrides.url ต้องขึ้นต้นด้วย https://")
		}
		if !sha512Hex.MatchString(m.Overrides.SHA512) {
			return errors.New("overrides.sha512 ไม่ถูกต้อง")
		}
	}
	return nil
}

func (f File) validate() error {
	switch f.Side {
	case SideBoth, SideClient, SideServer:
	default:
		return fmt.Errorf("side ไม่ถูกต้อง: %q", f.Side)
	}
	if !sha512Hex.MatchString(f.SHA512) {
		return errors.New("sha512 ต้องเป็น hex 128 ตัว")
	}
	if !strings.HasPrefix(f.URL, "https://") {
		return errors.New("url ต้องขึ้นต้นด้วย https://")
	}
	if !strings.HasPrefix(f.Path, "mods/") && !strings.HasPrefix(f.Path, "resourcepacks/") {
		return fmt.Errorf("path ต้องอยู่ใน mods/ หรือ resourcepacks/: %q", f.Path)
	}
	if path.Clean(f.Path) != f.Path || strings.Contains(f.Path, "\\") {
		return fmt.Errorf("path ไม่ปลอดภัย: %q", f.Path)
	}
	return nil
}

func (m *Manifest) filter(side Side) []File {
	var out []File
	for _, f := range m.Files {
		if f.Side == SideBoth || f.Side == side {
			out = append(out, f)
		}
	}
	return out
}

func (m *Manifest) ForClient() []File {
	return m.filter(SideClient)
}

func (m *Manifest) ForServer() []File {
	return m.filter(SideServer)
}
