//go:build windows

package install

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
)

func TestSyncStaleFileLockedByGame(t *testing.T) {
	old := []byte("old")
	fx := newFixture(t, map[string][]byte{"/o": old, "/n": []byte("new")})
	mods := filepath.Join(t.TempDir(), "packmods")
	tg := Targets{ModsDir: mods}
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/old.jar", "/o", old)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(filepath.Join(mods, "old.jar"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	err = SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/new.jar", "/n", []byte("new"))}, tg, st, nil)
	if userCode(t, err) != CodeFileLocked {
		t.Fatalf("err: %v", err)
	}
}

func TestSyncOverwriteLockedModByGame(t *testing.T) {
	v1, v2 := []byte("v1"), []byte("v2")
	fx := newFixture(t, map[string][]byte{"/1": v1, "/2": v2})
	mods := filepath.Join(t.TempDir(), "packmods")
	tg := Targets{ModsDir: mods}
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/a.jar", "/1", v1)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(filepath.Join(mods, "a.jar"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	err = SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/a.jar", "/2", v2)}, tg, st, nil)
	if userCode(t, err) != CodeFileLocked {
		t.Fatalf("err: %v", err)
	}
	noParts(t, mods)
}
