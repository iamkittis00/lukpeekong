//go:build windows

package install

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
)

func TestSyncResourcePackDirsDifferingOnlyInCase(t *testing.T) {
	pack := []byte("zip")
	fx := newFixture(t, map[string][]byte{"/p": pack})
	root := t.TempDir()
	d1 := filepath.Join(root, "resourcepacks")
	d2 := filepath.Join(root, "ResourcePacks")
	files := []manifest.File{fx.file("resourcepacks/p.zip", "/p", pack)}
	err := SyncFiles(context.Background(), fx.srv.Client(), files, Targets{ModsDir: filepath.Join(root, "m"), ResourcePackDirs: []string{d1, d2}}, newState(), nil)
	if userCode(t, err) != CodeManifestInvalid {
		t.Fatalf("err: %v", err)
	}
}

func TestSyncRenameOnlyCaseKeepsMod(t *testing.T) {
	a := []byte("alpha")
	fx := newFixture(t, map[string][]byte{"/a": a})
	mods := filepath.Join(t.TempDir(), "packmods")
	tg := Targets{ModsDir: mods}
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/Foo.jar", "/a", a)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/foo.jar", "/a", a)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(mods, "foo.jar")) {
		t.Fatal("mod removed after case-only rename")
	}
	if len(st.Files) != 1 {
		t.Fatalf("state: %v", st.Files)
	}
}

func TestSyncModsDirCaseChangedBetweenRuns(t *testing.T) {
	a, b := []byte("alpha"), []byte("beta")
	fx := newFixture(t, map[string][]byte{"/a": a, "/b": b})
	root := t.TempDir()
	lower := filepath.Join(root, "packmods")
	upper := filepath.Join(root, "PackMods")
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/old.jar", "/a", a)}, Targets{ModsDir: lower}, st, nil); err != nil {
		t.Fatal(err)
	}
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/new.jar", "/b", b)}, Targets{ModsDir: upper}, st, nil); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(lower, "old.jar")) {
		t.Fatal("stale jar left behind")
	}
	for k := range st.Files {
		if strings.HasSuffix(k, "old.jar") {
			t.Fatalf("stale entry kept: %s", k)
		}
	}
	if _, err := os.Stat(filepath.Join(lower, "new.jar")); err != nil {
		t.Fatal(err)
	}
}
