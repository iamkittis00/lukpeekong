package install

import (
	"os"
	"path/filepath"
	"testing"
)

func writeOptions(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "options.txt")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEnsureResourcePacksAppends(t *testing.T) {
	p := writeOptions(t, "version:3955\nlang:th_th\nresourcePacks:[\"vanilla\",\"file/x.zip\"]\nfov:0.5\n")
	if err := EnsureResourcePacks(p, []string{"fresh-animations.zip", "fa-player-extension.zip"}); err != nil {
		t.Fatal(err)
	}
	want := "version:3955\nlang:th_th\nresourcePacks:[\"vanilla\",\"file/x.zip\",\"file/fresh-animations.zip\",\"file/fa-player-extension.zip\"]\nfov:0.5\n"
	if got := readText(t, p); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestEnsureResourcePacksIdempotent(t *testing.T) {
	p := writeOptions(t, "resourcePacks:[\"vanilla\"]\n")
	packs := []string{"a.zip", "b.zip"}
	if err := EnsureResourcePacks(p, packs); err != nil {
		t.Fatal(err)
	}
	first := readText(t, p)
	if err := EnsureResourcePacks(p, packs); err != nil {
		t.Fatal(err)
	}
	if readText(t, p) != first {
		t.Fatal("changed on second run")
	}
}

func TestEnsureResourcePacksMissingFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "options.txt")
	if err := EnsureResourcePacks(p, []string{"a.zip"}); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, p); got != "resourcePacks:[\"vanilla\",\"file/a.zip\"]\n" {
		t.Fatalf("got %q", got)
	}
	noStray(t, dir, "options.txt")
}

func TestEnsureResourcePacksNoLineAppended(t *testing.T) {
	p := writeOptions(t, "lang:th_th\nfov:0.5")
	if err := EnsureResourcePacks(p, []string{"a.zip"}); err != nil {
		t.Fatal(err)
	}
	want := "lang:th_th\nfov:0.5\nresourcePacks:[\"vanilla\",\"file/a.zip\"]\n"
	if got := readText(t, p); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestEnsureResourcePacksKeepsCRLF(t *testing.T) {
	p := writeOptions(t, "lang:th_th\r\nresourcePacks:[\"vanilla\"]\r\nfov:0.5\r\n")
	if err := EnsureResourcePacks(p, []string{"a.zip"}); err != nil {
		t.Fatal(err)
	}
	want := "lang:th_th\r\nresourcePacks:[\"vanilla\",\"file/a.zip\"]\r\nfov:0.5\r\n"
	if got := readText(t, p); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestEnsureResourcePacksCRLFNoLine(t *testing.T) {
	p := writeOptions(t, "lang:th_th\r\n")
	if err := EnsureResourcePacks(p, []string{"a.zip"}); err != nil {
		t.Fatal(err)
	}
	want := "lang:th_th\r\nresourcePacks:[\"vanilla\",\"file/a.zip\"]\r\n"
	if got := readText(t, p); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestEnsureResourcePacksInvalidJSONNoWrite(t *testing.T) {
	orig := "lang:th_th\nresourcePacks:[vanilla,\nfov:0.5\n"
	dir := t.TempDir()
	p := filepath.Join(dir, "options.txt")
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureResourcePacks(p, []string{"a.zip"}); err == nil {
		t.Fatal("expected error")
	}
	if readText(t, p) != orig {
		t.Fatal("file was modified")
	}
	noStray(t, dir, "options.txt")
}

func TestEnsureResourcePacksKeepsThaiLines(t *testing.T) {
	p := writeOptions(t, "lastServer:ลูกพี่ก้อง\nresourcePacks:[]\n")
	if err := EnsureResourcePacks(p, []string{"a.zip"}); err != nil {
		t.Fatal(err)
	}
	want := "lastServer:ลูกพี่ก้อง\nresourcePacks:[\"file/a.zip\"]\n"
	if got := readText(t, p); got != want {
		t.Fatalf("got %q", got)
	}
}
