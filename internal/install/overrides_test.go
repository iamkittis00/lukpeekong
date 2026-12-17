package install

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type zipEntry struct {
	name string
	body string
}

func makeZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		f, err := w.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

func TestApplyOverridesConfigOnly(t *testing.T) {
	d1, d2 := t.TempDir(), t.TempDir()
	z := makeZip(t, []zipEntry{
		{"config/a.toml", "A"},
		{"config/sub/b.json", "B"},
		{"options.txt", "no"},
		{"mods/x.jar", "no"},
	})
	if err := ApplyOverrides(z, []string{d1, d2}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{d1, d2} {
		strictEqual(t, listFiles(t, d), []string{"config/a.toml", "config/sub/b.json"})
		if readText(t, filepath.Join(d, "config", "a.toml")) != "A" {
			t.Fatal("content")
		}
	}
}

func TestApplyOverridesOverwrites(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "config"), 0o755)
	os.WriteFile(filepath.Join(d, "config", "a.toml"), []byte("old"), 0o644)
	if err := ApplyOverrides(makeZip(t, []zipEntry{{"config/a.toml", "new"}}), []string{d}); err != nil {
		t.Fatal(err)
	}
	if readText(t, filepath.Join(d, "config", "a.toml")) != "new" {
		t.Fatal("not overwritten")
	}
	noStray(t, filepath.Join(d, "config"), "a.toml")
}

func TestApplyOverridesZipSlip(t *testing.T) {
	base := t.TempDir()
	d := filepath.Join(base, "game")
	os.MkdirAll(d, 0o755)
	z := makeZip(t, []zipEntry{{"config/ok.toml", "ok"}, {"config/../../evil", "x"}})
	if err := ApplyOverrides(z, []string{d}); err == nil {
		t.Fatal("expected error")
	}
	if len(listFiles(t, base)) != 0 {
		t.Fatalf("files written: %v", listFiles(t, base))
	}
}

func TestApplyOverridesRejectsBadNames(t *testing.T) {
	for _, name := range []string{"/config/a.toml", "config\\a.toml", "C:/config/a.toml", "config/a:b.toml", "../config/a.toml", "/etc/passwd"} {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			z := makeZip(t, []zipEntry{{"config/ok.toml", "ok"}, {name, "x"}})
			err := ApplyOverrides(z, []string{d})
			if err == nil {
				t.Fatal("expected error")
			}
			var ue *UserError
			if !asUserError(err, &ue) || ue.Code != CodeManifestInvalid {
				t.Fatalf("err %v", err)
			}
			if len(listFiles(t, d)) != 0 {
				t.Fatalf("files written: %v", listFiles(t, d))
			}
		})
	}
}

func TestApplyOverridesSizeCap(t *testing.T) {
	d := t.TempDir()
	big := strings.Repeat("a", 33<<20)
	z := makeZip(t, []zipEntry{{"config/ok.toml", "ok"}, {"config/big1", big}, {"config/big2", big}})
	err := ApplyOverrides(z, []string{d})
	var ue *UserError
	if err == nil || !asUserError(err, &ue) || ue.Code != CodeManifestInvalid {
		t.Fatalf("err %v", err)
	}
	if len(listFiles(t, d)) != 0 {
		t.Fatalf("files written: %v", listFiles(t, d))
	}
}

func TestApplyOverridesSkipsDirEntries(t *testing.T) {
	d := t.TempDir()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	w.Create("config/")
	f, _ := w.Create("config/a.toml")
	f.Write([]byte("A"))
	w.Close()
	if err := ApplyOverrides(buf.Bytes(), []string{d}); err != nil {
		t.Fatal(err)
	}
	strictEqual(t, listFiles(t, d), []string{"config/a.toml"})
}

func TestApplyOverridesBadZip(t *testing.T) {
	if err := ApplyOverrides([]byte("nope"), []string{t.TempDir()}); err == nil {
		t.Fatal("expected error")
	}
}

func asUserError(err error, target **UserError) bool {
	return errors.As(err, target)
}
