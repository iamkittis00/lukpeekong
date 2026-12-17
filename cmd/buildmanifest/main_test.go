package main

import (
	"archive/zip"
	"crypto/sha512"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
	"github.com/iamkittis00/lukpeekong/internal/pack"
)

func hex512(c string) string {
	h := sha512.Sum512([]byte(c))
	return hex.EncodeToString(h[:])
}

func TestEmitWritesManifest(t *testing.T) {
	tmp := t.TempDir()
	ov := filepath.Join(tmp, "overrides")
	if err := os.MkdirAll(filepath.Join(ov, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ov, "config", "a.toml"), []byte("x=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ov, "config", ".keep"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	src := pack.Source{PackVersion: 3, Minecraft: "1.21.1", Server: manifest.Server{Name: "s", Address: "a:1"}}
	lock := Lock{FabricLoader: "0.16.0", Files: []manifest.File{
		{Slug: "a", Path: "mods/a.jar", URL: "https://x/a.jar", SHA512: hex512("a"), Side: manifest.SideBoth, Size: 1},
		{Slug: "b", Path: "mods/b.jar", URL: "https://x/b.jar", SHA512: hex512("b"), Side: manifest.SideClient, Size: 2},
	}}
	out := filepath.Join(tmp, "dist")
	if err := emit(src, lock, ov, out, "https://h/d", "1.2.3"); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := manifest.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	zb, err := os.ReadFile(filepath.Join(out, "overrides.zip"))
	if err != nil {
		t.Fatal(err)
	}
	h := sha512.Sum512(zb)
	if m.Overrides.SHA512 != hex.EncodeToString(h[:]) {
		t.Fatal("sha512 ของ overrides ไม่ตรง")
	}
	if m.Overrides.Size != int64(len(zb)) || m.Overrides.URL != "https://h/d/overrides.zip" {
		t.Fatalf("overrides: %+v", m.Overrides)
	}
	if m.InstallerURL != "https://h/d/LukPeeKong-Setup.exe" || m.InstallerMinVersion != "1.2.3" {
		t.Fatalf("installer: %q %q", m.InstallerURL, m.InstallerMinVersion)
	}
	if m.FabricLoader != "0.16.0" || m.PackVersion != 3 || m.Minecraft != "1.21.1" || len(m.Files) != 2 {
		t.Fatalf("manifest: %+v", m)
	}
	zr, err := zip.NewReader(strings.NewReader(string(zb)), int64(len(zb)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, zf := range zr.File {
		names = append(names, zf.Name)
	}
	if len(names) != 1 || names[0] != "config/a.toml" {
		t.Fatalf("zip: %v", names)
	}
}

func TestEmitRejectsEmptyLoader(t *testing.T) {
	tmp := t.TempDir()
	err := emit(pack.Source{PackVersion: 1, Minecraft: "1.21.1"}, Lock{}, tmp, filepath.Join(tmp, "o"), "https://h", "1")
	if err == nil {
		t.Fatal("ต้อง error เมื่อไม่มี fabricLoader")
	}
}

func TestPickStableLoader(t *testing.T) {
	body := `[{"loader":{"version":"0.17.0-beta.1","stable":false}},{"loader":{"version":"0.16.9","stable":true}},{"loader":{"version":"0.16.8","stable":true}}]`
	v, err := pickStableLoader(strings.NewReader(body))
	if err != nil || v != "0.16.9" {
		t.Fatalf("%q %v", v, err)
	}
	if _, err := pickStableLoader(strings.NewReader(`[]`)); err == nil {
		t.Fatal("ต้อง error เมื่อไม่มีรุ่น stable")
	}
}
