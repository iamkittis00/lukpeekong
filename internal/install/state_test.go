package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateRoundTrip(t *testing.T) {
	p := NewPaths(filepath.Join(t.TempDir(), "สมชาย ใจดี", ".minecraft"))
	want := State{
		PackVersion:      3,
		Files:            map[string]string{filepath.Join(p.PackModsDir, "a.jar"): "abc"},
		ServerAddress:    "example.test:25565",
		FirstInstallDone: true,
	}
	if err := SaveState(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadState(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.PackVersion != 3 || got.ServerAddress != want.ServerAddress || !got.FirstInstallDone || len(got.Files) != 1 {
		t.Fatalf("got %+v", got)
	}
	for k, v := range want.Files {
		if got.Files[k] != v {
			t.Fatalf("file %q: got %q want %q", k, got.Files[k], v)
		}
	}
}

func TestLoadStateMissingIsEmpty(t *testing.T) {
	p := NewPaths(t.TempDir())
	s, err := LoadState(p)
	if err != nil {
		t.Fatal(err)
	}
	if s.Files == nil || len(s.Files) != 0 || s.PackVersion != 0 {
		t.Fatalf("got %+v", s)
	}
}

func TestLoadStateCorruptReturnsEmptyAndError(t *testing.T) {
	p := NewPaths(t.TempDir())
	if err := os.MkdirAll(p.PackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.PackDir, ".installed.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadState(p)
	if err == nil {
		t.Fatal("want error")
	}
	if s.Files == nil || len(s.Files) != 0 {
		t.Fatalf("got %+v", s)
	}
}

func TestSaveStateLeavesNoTmp(t *testing.T) {
	p := NewPaths(t.TempDir())
	if err := SaveState(p, State{Files: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(p.PackDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != ".installed.json" {
		t.Fatalf("entries: %v", entries)
	}
}
