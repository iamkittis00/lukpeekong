package install

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func copyProfiles(t *testing.T) (string, []byte) {
	t.Helper()
	src := readTestdata(t, "launcher_profiles.json")
	path := filepath.Join(t.TempDir(), "launcher_profiles.json")
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	return path, src
}

func profilesOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	profiles, ok := m["profiles"].(map[string]any)
	if !ok {
		t.Fatal("no profiles")
	}
	return profiles
}

func TestUpsertPreservesUnknown(t *testing.T) {
	path, src := copyProfiles(t)
	p := NewPaths(filepath.Join(t.TempDir(), "สมชาย ใจดี", ".minecraft"))
	if err := UpsertLauncherProfile(path, p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got, want := decodeObject(t, data), decodeObject(t, src)
	gp := profilesOf(t, got)
	entry, ok := gp[ProfileKey].(map[string]any)
	if !ok {
		t.Fatal("no lukpeekong profile")
	}
	if entry["name"] != DisplayName || entry["type"] != "custom" || entry["lastVersionId"] != VersionID ||
		entry["gameDir"] != p.PackDir || entry["javaArgs"] != "-Xmx4G -XX:+UseG1GC" {
		t.Fatalf("entry = %v", entry)
	}
	if s, _ := entry["created"].(string); s == "" {
		t.Fatal("created not set")
	}
	delete(gp, ProfileKey)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("existing content changed:\n%v\n%v", got, want)
	}
	bak, err := os.ReadFile(path + ".lukpeekong.bak")
	if err != nil {
		t.Fatal(err)
	}
	if string(bak) != string(src) {
		t.Fatal("backup differs from original")
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp left behind")
	}
}

func TestUpsertTwiceIdempotent(t *testing.T) {
	path, src := copyProfiles(t)
	p := NewPaths(t.TempDir())
	if err := UpsertLauncherProfile(path, p); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(path)
	if err := UpsertLauncherProfile(path, p); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(path)
	if string(first) != string(second) {
		t.Fatal("second upsert changed the file")
	}
	bak, _ := os.ReadFile(path + ".lukpeekong.bak")
	if string(bak) != string(src) {
		t.Fatal("backup is no longer the original")
	}
}

func TestUpsertKeepsExistingProfileExtras(t *testing.T) {
	path, _ := copyProfiles(t)
	p := NewPaths(t.TempDir())
	if err := UpsertLauncherProfile(path, p); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	m := decodeObject(t, data)
	entry := profilesOf(t, m)[ProfileKey].(map[string]any)
	entry["javaDir"] = `C:\java\bin\javaw.exe`
	entry["icon"] = "Dirt"
	entry["lastUsed"] = "2025-01-01T00:00:00.000Z"
	entry["name"] = "ชื่อที่เปลี่ยน"
	entry["gameDir"] = "elsewhere"
	edited := mustMarshal(t, m)
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	created := entry["created"]
	if err := UpsertLauncherProfile(path, p); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	got := profilesOf(t, decodeObject(t, data))[ProfileKey].(map[string]any)
	if got["javaDir"] != `C:\java\bin\javaw.exe` || got["icon"] != "Dirt" || got["lastUsed"] != "2025-01-01T00:00:00.000Z" || got["created"] != created {
		t.Fatalf("extras lost: %v", got)
	}
	if got["name"] != DisplayName || got["gameDir"] != p.PackDir {
		t.Fatalf("managed keys not restored: %v", got)
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	data, err := marshalJSON(v, true)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestUpsertInvalidJSONLeavesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher_profiles.json")
	broken := []byte(`{"profiles": {`)
	if err := os.WriteFile(path, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpsertLauncherProfile(path, NewPaths(t.TempDir())); err == nil {
		t.Fatal("expected error")
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(broken) {
		t.Fatal("file modified")
	}
	if _, err := os.Stat(path + ".lukpeekong.bak"); !os.IsNotExist(err) {
		t.Fatal("backup created for invalid file")
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp left")
	}
}

func TestUpsertMissingFileErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher_profiles.json")
	if err := UpsertLauncherProfile(path, NewPaths(t.TempDir())); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("file created")
	}
}

func TestUpsertCreatesProfilesWhenAbsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher_profiles.json")
	if err := os.WriteFile(path, []byte(`{"settings":{"a":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpsertLauncherProfile(path, NewPaths(t.TempDir())); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	m := decodeObject(t, data)
	if _, ok := profilesOf(t, m)[ProfileKey]; !ok {
		t.Fatal("profile missing")
	}
	if m["settings"] == nil {
		t.Fatal("settings lost")
	}
}

func TestRemoveLauncherProfile(t *testing.T) {
	path, src := copyProfiles(t)
	if err := UpsertLauncherProfile(path, NewPaths(t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if err := RemoveLauncherProfile(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	got, want := decodeObject(t, data), decodeObject(t, src)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("remove changed other content:\n%v\n%v", got, want)
	}
}

func TestRemoveLauncherProfileNoop(t *testing.T) {
	if err := RemoveLauncherProfile(filepath.Join(t.TempDir(), "missing.json")); err != nil {
		t.Fatalf("missing file: %v", err)
	}
	path, src := copyProfiles(t)
	if err := RemoveLauncherProfile(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(src) {
		t.Fatal("file rewritten although profile absent")
	}
}

func TestRemoveLauncherProfileInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launcher_profiles.json")
	broken := []byte(`{oops`)
	os.WriteFile(path, broken, 0o644)
	if err := RemoveLauncherProfile(path); err == nil {
		t.Fatal("expected error")
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(broken) {
		t.Fatal("file modified")
	}
}

func TestDetectLaunchers(t *testing.T) {
	touch := func(dir, name string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("official only", func(t *testing.T) {
		mc := filepath.Join(t.TempDir(), "mc")
		touch(mc, "launcher_profiles.json")
		got := DetectLaunchers(mc, filepath.Join(t.TempDir(), ".tlauncher"))
		want := Launchers{OfficialProfileFiles: []string{filepath.Join(mc, "launcher_profiles.json")}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("both official files in order", func(t *testing.T) {
		mc := filepath.Join(t.TempDir(), "mc")
		touch(mc, "launcher_profiles_microsoft_store.json")
		touch(mc, "launcher_profiles.json")
		got := DetectLaunchers(mc, "")
		want := []string{filepath.Join(mc, "launcher_profiles.json"), filepath.Join(mc, "launcher_profiles_microsoft_store.json")}
		if !reflect.DeepEqual(got.OfficialProfileFiles, want) || got.TLauncher {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("tlauncher by profiles file", func(t *testing.T) {
		mc := filepath.Join(t.TempDir(), "mc")
		touch(mc, "TlauncherProfiles.json")
		got := DetectLaunchers(mc, filepath.Join(t.TempDir(), "none"))
		if len(got.OfficialProfileFiles) != 0 || !got.TLauncher {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("tlauncher by directory", func(t *testing.T) {
		tl := filepath.Join(t.TempDir(), ".tlauncher")
		os.MkdirAll(tl, 0o755)
		got := DetectLaunchers(filepath.Join(t.TempDir(), "mc"), tl)
		if len(got.OfficialProfileFiles) != 0 || !got.TLauncher {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("both", func(t *testing.T) {
		mc := filepath.Join(t.TempDir(), "mc")
		touch(mc, "launcher_profiles.json")
		tl := filepath.Join(t.TempDir(), ".tlauncher")
		os.MkdirAll(tl, 0o755)
		got := DetectLaunchers(mc, tl)
		if len(got.OfficialProfileFiles) != 1 || !got.TLauncher {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("neither", func(t *testing.T) {
		got := DetectLaunchers(filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b"))
		if len(got.OfficialProfileFiles) != 0 || got.TLauncher {
			t.Fatalf("got %+v", got)
		}
	})
}

func TestDefaultMinecraftDir(t *testing.T) {
	dir, err := DefaultMinecraftDir()
	if err != nil {
		t.Skip(err)
	}
	if filepath.Base(dir) != ".minecraft" {
		t.Fatalf("dir = %s", dir)
	}
}
