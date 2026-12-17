package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	profileJavaArgs = "-Xmx4G -XX:+UseG1GC"
	backupSuffix    = ".lukpeekong.bak"
)

type Launchers struct {
	OfficialProfileFiles []string
	TLauncher            bool
}

func DetectLaunchers(minecraftDir, tlauncherDir string) Launchers {
	var l Launchers
	for _, name := range []string{"launcher_profiles.json", "launcher_profiles_microsoft_store.json"} {
		path := filepath.Join(minecraftDir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			l.OfficialProfileFiles = append(l.OfficialProfileFiles, path)
		}
	}
	if info, err := os.Stat(filepath.Join(minecraftDir, "TlauncherProfiles.json")); err == nil && !info.IsDir() {
		l.TLauncher = true
	}
	if tlauncherDir != "" {
		if info, err := os.Stat(tlauncherDir); err == nil && info.IsDir() {
			l.TLauncher = true
		}
	}
	return l
}

func DefaultMinecraftDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, ".minecraft"), nil
}

func readProfilesFile(path string) ([]byte, map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fsError(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		return nil, nil, fmt.Errorf("launcher profiles file is not a valid json object: %s", path)
	}
	return data, top, nil
}

func decodeObjectField(top map[string]json.RawMessage, key string) (map[string]json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	raw, ok := top[key]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return obj, nil
	}
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("launcher profiles field %q is not an object", key)
	}
	return obj, nil
}

func setObjectField(top map[string]json.RawMessage, key string, obj map[string]json.RawMessage) error {
	raw, err := marshalJSON(obj, false)
	if err != nil {
		return err
	}
	top[key] = bytes.TrimSpace(raw)
	return nil
}

func UpsertLauncherProfile(path string, p Paths) error {
	data, top, err := readProfilesFile(path)
	if err != nil {
		return err
	}
	profiles, err := decodeObjectField(top, "profiles")
	if err != nil {
		return err
	}
	entry, err := decodeObjectField(profiles, ProfileKey)
	if err != nil {
		return err
	}
	if _, ok := entry["created"]; !ok {
		entry["created"] = mustRaw(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	entry["name"] = mustRaw(DisplayName)
	entry["type"] = mustRaw("custom")
	entry["lastVersionId"] = mustRaw(VersionID)
	entry["gameDir"] = mustRaw(p.PackDir)
	entry["javaArgs"] = mustRaw(profileJavaArgs)
	if err := setObjectField(profiles, ProfileKey, entry); err != nil {
		return err
	}
	if err := setObjectField(top, "profiles", profiles); err != nil {
		return err
	}
	return writeProfiles(path, data, top)
}

func RemoveLauncherProfile(path string) error {
	data, top, err := readProfilesFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	profiles, err := decodeObjectField(top, "profiles")
	if err != nil {
		return err
	}
	if _, ok := profiles[ProfileKey]; !ok {
		return nil
	}
	delete(profiles, ProfileKey)
	if err := setObjectField(top, "profiles", profiles); err != nil {
		return err
	}
	return writeProfiles(path, data, top)
}

func writeProfiles(path string, original []byte, top map[string]json.RawMessage) error {
	out, err := marshalJSON(top, true)
	if err != nil {
		return err
	}
	if err := backupOnce(path+backupSuffix, original); err != nil {
		return err
	}
	return writeFileAtomic(path, out)
}

func backupOnce(bak string, original []byte) error {
	f, err := os.OpenFile(bak, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return fsError(err)
	}
	if _, err := f.Write(original); err != nil {
		f.Close()
		os.Remove(bak)
		return fsError(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(bak)
		return fsError(err)
	}
	return nil
}
