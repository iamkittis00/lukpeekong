package install

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
)

func init() {
	launcherRunning = func() bool { return false }
}

type runEnv struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	m      manifest.Manifest
	bodies map[string][]byte
	hits   map[string]int
}

func newRunEnv(t *testing.T) *runEnv {
	t.Helper()
	e := &runEnv{t: t, bodies: map[string][]byte{}, hits: map[string]int{}}
	e.m = manifest.Manifest{
		PackVersion:         1,
		Minecraft:           "1.21.1",
		FabricLoader:        "0.20.1",
		InstallerMinVersion: "1.0.0",
		InstallerURL:        "https://example.test/download",
		Server:              manifest.Server{Name: DisplayName, Address: "play.example.test:25565"},
	}
	e.bodies["/v2/versions/loader/1.21.1/0.20.1/profile/json"] = readTestdata(t, "fabric_profile.json")
	e.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		e.hits[r.URL.Path]++
		var body []byte
		ok := true
		if r.URL.Path == "/manifest.json" {
			body, _ = json.Marshal(e.m)
		} else {
			body, ok = e.bodies[r.URL.Path]
		}
		e.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *runEnv) hitCount(path string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.hits[path]
}

func (e *runEnv) addFile(path, slug string, body []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bodies["/"+path] = body
	e.m.Files = append(e.m.Files, manifest.File{Slug: slug, Path: path, URL: e.srv.URL + "/" + path, SHA512: sum(body), Side: manifest.SideBoth, Size: int64(len(body))})
}

func (e *runEnv) removeFile(path string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var kept []manifest.File
	for _, f := range e.m.Files {
		if f.Path != path {
			kept = append(kept, f)
		}
	}
	e.m.Files = kept
}

func (e *runEnv) setOverrides(data []byte, declaredSum string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bodies["/overrides.zip"] = data
	if declaredSum == "" {
		declaredSum = sum(data)
	}
	e.m.Overrides = manifest.Overrides{URL: e.srv.URL + "/overrides.zip", SHA512: declaredSum, Size: int64(len(data))}
}

func (e *runEnv) setManifest(f func(m *manifest.Manifest)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(&e.m)
}

func (e *runEnv) opts(mc string) RunOptions {
	return RunOptions{
		MinecraftDir:     mc,
		ManifestURL:      e.srv.URL + "/manifest.json",
		FabricMetaURL:    e.srv.URL,
		InstallerVersion: "1.0.0",
		HTTP:             e.srv.Client(),
		Log:              slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func (e *runEnv) standardPack() {
	e.addFile("mods/a.jar", "a", []byte("jar-a"))
	e.addFile("mods/b.jar", "b", []byte("jar-b"))
	e.addFile("resourcepacks/fa.zip", "fresh-animations", []byte("pack-fa"))
	e.addFile("resourcepacks/ext.zip", "fa-player-extension", []byte("pack-ext"))
}

func newMC(t *testing.T, official, tlauncher bool) string {
	t.Helper()
	mc := filepath.Join(t.TempDir(), "สมชาย ใจดี", "แอพ ดาต้า", ".minecraft")
	if err := os.MkdirAll(mc, 0o755); err != nil {
		t.Fatal(err)
	}
	if official {
		if err := os.WriteFile(filepath.Join(mc, "launcher_profiles.json"), readTestdata(t, "launcher_profiles.json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if tlauncher {
		if err := os.WriteFile(filepath.Join(mc, "TlauncherProfiles.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return mc
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func stubRunning(t *testing.T, running bool) {
	t.Helper()
	prev := launcherRunning
	launcherRunning = func() bool { return running }
	t.Cleanup(func() { launcherRunning = prev })
}

func mustRun(t *testing.T, o RunOptions) Result {
	t.Helper()
	res, err := Run(context.Background(), o, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

func serverList(t *testing.T, path string) []string {
	t.Helper()
	_, list := readServersRaw(t, path)
	return namesIPs(t, list)
}

func profileKeys(t *testing.T, path string) map[string]any {
	t.Helper()
	top := decodeObject(t, read(t, path))
	profiles, ok := top["profiles"].(map[string]any)
	if !ok {
		t.Fatal("no profiles object")
	}
	return profiles
}

func TestRunFreshOfficial(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, false)
	p := NewPaths(mc)

	var last Progress
	res, err := Run(context.Background(), e.opts(mc), func(pr Progress) { last = pr })
	if err != nil {
		t.Fatal(err)
	}
	if res.PackVersion != 1 || res.InstallerOutdated || len(res.Launchers.OfficialProfileFiles) != 1 {
		t.Fatalf("result %+v", res)
	}
	if last.Total != 4 || last.Done != 4 {
		t.Fatalf("progress %+v", last)
	}

	ver := decodeObject(t, read(t, versionFile(p)))
	if ver["id"] != VersionID {
		t.Fatalf("version id %v", ver["id"])
	}
	if !strings.Contains(string(read(t, versionFile(p))), "-Dfabric.addMods="+strings.ReplaceAll(p.PackModsDir, `\`, `\\`)) {
		t.Fatal("addMods arg missing or wrong")
	}
	profiles := profileKeys(t, filepath.Join(mc, "launcher_profiles.json"))
	entry, ok := profiles[ProfileKey].(map[string]any)
	if !ok || entry["gameDir"] != p.PackDir || entry["lastVersionId"] != VersionID {
		t.Fatalf("profile %v", profiles[ProfileKey])
	}
	if profiles["abc123"] == nil || profiles["def456"] == nil {
		t.Fatal("friend profiles lost")
	}
	if string(read(t, filepath.Join(p.PackModsDir, "a.jar"))) != "jar-a" || string(read(t, filepath.Join(p.PackModsDir, "b.jar"))) != "jar-b" {
		t.Fatal("jars wrong")
	}
	strictEqual(t, serverList(t, filepath.Join(p.PackDir, "servers.dat")), []string{DisplayName + "|play.example.test:25565"})
	opts := string(read(t, filepath.Join(p.PackDir, "options.txt")))
	if !strings.Contains(opts, `"file/fa.zip"`) {
		t.Fatalf("options %q", opts)
	}
	if string(read(t, filepath.Join(p.PackDir, "resourcepacks", "fa.zip"))) != "pack-fa" {
		t.Fatal("resource pack missing")
	}
	st, err := LoadState(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.PackVersion != 1 || !st.FirstInstallDone || st.ServerAddress != "play.example.test:25565" || len(st.Files) != 4 {
		t.Fatalf("state %+v", st)
	}
	for _, rel := range []string{"mods", "servers.dat", "options.txt", "resourcepacks"} {
		if exists(filepath.Join(mc, rel)) {
			t.Fatalf("%s must not be created in minecraft dir", rel)
		}
	}
	noParts(t, p.PackModsDir)
}

func TestRunTLauncher(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, false, true)
	p := NewPaths(mc)

	res := mustRun(t, e.opts(mc))
	if !res.Launchers.TLauncher {
		t.Fatalf("result %+v", res)
	}
	strictEqual(t, serverList(t, filepath.Join(mc, "servers.dat")), []string{DisplayName + "|play.example.test:25565"})
	strictEqual(t, serverList(t, filepath.Join(p.PackDir, "servers.dat")), []string{DisplayName + "|play.example.test:25565"})
	for _, dir := range []string{mc, p.PackDir} {
		if !strings.Contains(string(read(t, filepath.Join(dir, "options.txt"))), `"file/fa.zip"`) {
			t.Fatalf("options.txt in %s", dir)
		}
		if string(read(t, filepath.Join(dir, "resourcepacks", "fa.zip"))) != "pack-fa" {
			t.Fatalf("resource pack in %s", dir)
		}
	}
	if exists(filepath.Join(mc, "mods")) {
		t.Fatal("mods dir created in minecraft dir")
	}
}

func TestRunUpdateChangesAddress(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, false)
	p := NewPaths(mc)
	mustRun(t, e.opts(mc))

	e.removeFile("mods/b.jar")
	e.setManifest(func(m *manifest.Manifest) {
		m.PackVersion = 2
		m.Server.Address = "new.example.test:25565"
	})
	res := mustRun(t, e.opts(mc))
	if res.PackVersion != 2 {
		t.Fatalf("result %+v", res)
	}
	strictEqual(t, serverList(t, filepath.Join(p.PackDir, "servers.dat")), []string{DisplayName + "|new.example.test:25565"})
	if exists(filepath.Join(p.PackModsDir, "b.jar")) || !exists(filepath.Join(p.PackModsDir, "a.jar")) {
		t.Fatal("stale jar handling wrong")
	}
	st, _ := LoadState(p)
	if st.PackVersion != 2 || st.ServerAddress != "new.example.test:25565" || len(st.Files) != 3 {
		t.Fatalf("state %+v", st)
	}
}

func TestRunInstallerOutdated(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	e.setManifest(func(m *manifest.Manifest) { m.InstallerMinVersion = "1.2.0" })
	mc := newMC(t, true, false)
	res := mustRun(t, e.opts(mc))
	if !res.InstallerOutdated || res.InstallerURL != "https://example.test/download" {
		t.Fatalf("result %+v", res)
	}
	if !exists(filepath.Join(NewPaths(mc).PackModsDir, "a.jar")) {
		t.Fatal("install must still succeed")
	}
}

func TestRunInstallerUnparseableVersion(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, false)
	o := e.opts(mc)
	o.InstallerVersion = "dev-build"
	if res := mustRun(t, o); res.InstallerOutdated {
		t.Fatal("unparseable installer version must not be outdated")
	}
	e.setManifest(func(m *manifest.Manifest) { m.InstallerMinVersion = "soon" })
	o.InstallerVersion = "1.0.0"
	if res := mustRun(t, o); res.InstallerOutdated {
		t.Fatal("unparseable minimum version must not be outdated")
	}
}

func TestInstallerOutdatedTable(t *testing.T) {
	cases := []struct {
		have, min string
		want      bool
	}{
		{"1.0.0", "1.2.0", true},
		{"v1.2.0", "1.2.0", false},
		{"1.10.0", "1.9.0", false},
		{"1.9.0", "1.10.0", true},
		{"0.9.9", "1.0.0", true},
		{"1.0.0", "", false},
		{"", "1.0.0", false},
		{"1.0", "1.0.1", false},
		{"1.0.0-beta", "1.0.1", false},
	}
	for _, c := range cases {
		if got := installerOutdated(c.have, c.min, nil); got != c.want {
			t.Errorf("%q vs %q: got %v", c.have, c.min, got)
		}
	}
}

func TestRunNoMinecraft(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	base := t.TempDir()
	for _, dir := range []string{"", filepath.Join(base, "missing")} {
		_, err := Run(context.Background(), e.opts(dir), nil)
		if err == nil || userCode(t, err) != CodeNoMinecraft {
			t.Fatalf("dir %q: %v", dir, err)
		}
	}
	file := filepath.Join(base, "afile")
	os.WriteFile(file, []byte("x"), 0o644)
	if _, err := Run(context.Background(), e.opts(file), nil); err == nil || userCode(t, err) != CodeNoMinecraft {
		t.Fatalf("file as dir: %v", err)
	}
}

func TestRunManifestInvalid(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	e.setManifest(func(m *manifest.Manifest) { m.PackVersion = 0 })
	mc := newMC(t, true, false)
	_, err := Run(context.Background(), e.opts(mc), nil)
	if err == nil || userCode(t, err) != CodeManifestInvalid {
		t.Fatalf("got %v", err)
	}
	if exists(NewPaths(mc).PackDir) {
		t.Fatal("nothing may be written")
	}
}

func TestRunManifestTooLarge(t *testing.T) {
	big := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte(" "), 2<<20))
	}))
	defer big.Close()
	e := newRunEnv(t)
	mc := newMC(t, true, false)
	o := e.opts(mc)
	o.ManifestURL = big.URL
	o.HTTP = big.Client()
	_, err := Run(context.Background(), o, nil)
	if err == nil || userCode(t, err) != CodeManifestInvalid {
		t.Fatalf("got %v", err)
	}
}

func TestRunSavesStateWhenSyncFails(t *testing.T) {
	e := newRunEnv(t)
	e.addFile("mods/good.jar", "good", []byte("jar-good"))
	e.addFile("mods/bad.jar", "bad", []byte("jar-bad"))
	e.mu.Lock()
	delete(e.bodies, "/mods/bad.jar")
	e.mu.Unlock()
	mc := newMC(t, true, false)
	p := NewPaths(mc)
	if err := os.MkdirAll(p.PackModsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.PackModsDir, "good.jar"), []byte("jar-good"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Run(context.Background(), e.opts(mc), nil)
	if err == nil || userCode(t, err) != CodeNoNetwork {
		t.Fatalf("got %v", err)
	}
	st, lerr := LoadState(p)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if _, ok := st.Files[filepath.Join(p.PackModsDir, "good.jar")]; !ok {
		t.Fatalf("finished file not recorded: %+v", st.Files)
	}
	if st.FirstInstallDone {
		t.Fatal("failed run must not mark install done")
	}
	noParts(t, p.PackModsDir)

	e.mu.Lock()
	e.bodies["/mods/bad.jar"] = []byte("jar-bad")
	e.mu.Unlock()
	mustRun(t, e.opts(mc))
	if !exists(filepath.Join(p.PackModsDir, "bad.jar")) {
		t.Fatal("retry must finish the install")
	}
}

func TestDedupeFold(t *testing.T) {
	got := dedupeFold([]string{`C:\a\Packs`, `c:\A\packs`, `C:\b`})
	if len(got) != 2 || got[0] != `C:\a\Packs` || got[1] != `C:\b` {
		t.Fatalf("got %v", got)
	}
}

func TestRunDifferentCaseSecondRun(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("case-insensitive file system only")
	}
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, false)
	mustRun(t, e.opts(mc))
	upper := strings.ToUpper(mc)
	if _, err := os.Stat(upper); err != nil {
		t.Skip("path not case-insensitive here")
	}
	e.setManifest(func(m *manifest.Manifest) { m.PackVersion = 2 })
	mustRun(t, e.opts(upper))
	st, err := LoadState(NewPaths(upper))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for k := range st.Files {
		if seen[strings.ToLower(k)] {
			t.Fatalf("duplicate keys differing by case: %v", st.Files)
		}
		seen[strings.ToLower(k)] = true
	}
	if len(st.Files) != 4 {
		t.Fatalf("state files %v", st.Files)
	}
	if !exists(filepath.Join(NewPaths(mc).PackModsDir, "a.jar")) {
		t.Fatal("jar lost")
	}
}

func TestRunCorruptStateCleansModsDir(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, false)
	p := NewPaths(mc)
	os.MkdirAll(p.PackModsDir, 0o755)
	os.WriteFile(filepath.Join(p.PackDir, ".installed.json"), []byte("{not json"), 0o644)
	os.WriteFile(filepath.Join(p.PackModsDir, "old-removed.jar"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(p.PackModsDir, "a.jar"), []byte("stale-content"), 0o644)

	mustRun(t, e.opts(mc))
	if exists(filepath.Join(p.PackModsDir, "old-removed.jar")) {
		t.Fatal("unlisted jar survived a corrupt state")
	}
	if string(read(t, filepath.Join(p.PackModsDir, "a.jar"))) != "jar-a" {
		t.Fatal("listed jar not repaired")
	}
	st, err := LoadState(p)
	if err != nil || len(st.Files) != 4 {
		t.Fatalf("state %+v err %v", st, err)
	}
}

func TestRunRemovesStrayPartFiles(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, false)
	p := NewPaths(mc)
	mustRun(t, e.opts(mc))
	os.WriteFile(filepath.Join(p.PackModsDir, "c.jar.part"), []byte("half"), 0o644)
	mustRun(t, e.opts(mc))
	noParts(t, p.PackModsDir)
}

func TestRunRefusesWhileLauncherRunning(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, false)
	p := NewPaths(mc)
	stubRunning(t, true)

	_, err := Run(context.Background(), e.opts(mc), nil)
	if err == nil || userCode(t, err) != CodeLauncherRunning {
		t.Fatalf("got %v", err)
	}
	if exists(p.PackDir) || exists(filepath.Join(mc, "versions")) {
		t.Fatal("nothing may be written while the launcher runs")
	}
	if strings.Contains(string(read(t, filepath.Join(mc, "launcher_profiles.json"))), ProfileKey) {
		t.Fatal("profiles file touched")
	}
}

func TestRunIgnoresLauncherCheckWithoutOfficialProfiles(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, false, true)
	stubRunning(t, true)
	mustRun(t, e.opts(mc))
}

func TestRunOverridesAppliedOnlyWhenChanged(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	e.setOverrides(zipOf(t, map[string]string{"config/sodium.json": "A", "options.txt": "ignored"}), "")
	mc := newMC(t, true, false)
	p := NewPaths(mc)
	cfg := filepath.Join(p.PackDir, "config", "sodium.json")

	mustRun(t, e.opts(mc))
	if string(read(t, cfg)) != "A" || e.hitCount("/overrides.zip") != 1 {
		t.Fatalf("first run: %q hits %d", read(t, cfg), e.hitCount("/overrides.zip"))
	}
	if err := os.WriteFile(cfg, []byte("friend"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRun(t, e.opts(mc))
	if string(read(t, cfg)) != "friend" || e.hitCount("/overrides.zip") != 1 {
		t.Fatalf("second run re-applied overrides: %q hits %d", read(t, cfg), e.hitCount("/overrides.zip"))
	}
	e.setOverrides(zipOf(t, map[string]string{"config/sodium.json": "B"}), "")
	mustRun(t, e.opts(mc))
	if string(read(t, cfg)) != "B" || e.hitCount("/overrides.zip") != 2 {
		t.Fatalf("third run: %q hits %d", read(t, cfg), e.hitCount("/overrides.zip"))
	}
	st, _ := LoadState(p)
	if st.OverridesSHA512 != e.m.Overrides.SHA512 {
		t.Fatal("override hash not stored")
	}
}

func TestRunOverridesIntoTLauncherDir(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	e.setOverrides(zipOf(t, map[string]string{"config/x.json": "1"}), "")
	mc := newMC(t, false, true)
	mustRun(t, e.opts(mc))
	for _, dir := range []string{mc, NewPaths(mc).PackDir} {
		if string(read(t, filepath.Join(dir, "config", "x.json"))) != "1" {
			t.Fatalf("overrides missing in %s", dir)
		}
	}
}

func TestRunOverridesHashMismatch(t *testing.T) {
	e := newRunEnv(t)
	e.standardPack()
	e.setOverrides(zipOf(t, map[string]string{"config/sodium.json": "A"}), sum([]byte("something else")))
	mc := newMC(t, true, false)
	p := NewPaths(mc)
	_, err := Run(context.Background(), e.opts(mc), nil)
	if err == nil || userCode(t, err) != CodeHashMismatch {
		t.Fatalf("got %v", err)
	}
	if exists(filepath.Join(p.PackDir, "config")) {
		t.Fatal("unverified overrides were applied")
	}
	st, _ := LoadState(p)
	if st.OverridesSHA512 != "" || st.FirstInstallDone {
		t.Fatalf("state %+v", st)
	}
}

func TestRunResourcePackOrder(t *testing.T) {
	e := newRunEnv(t)
	e.addFile("resourcepacks/ext.zip", "fa-player-extension", []byte("pack-ext"))
	e.addFile("mods/a.jar", "a", []byte("jar-a"))
	e.addFile("resourcepacks/other.zip", "other", []byte("pack-other"))
	e.addFile("resourcepacks/fa.zip", "fresh-animations", []byte("pack-fa"))
	mc := newMC(t, true, false)
	mustRun(t, e.opts(mc))
	opts := string(read(t, filepath.Join(NewPaths(mc).PackDir, "options.txt")))
	want := `resourcePacks:["vanilla","file/fa.zip","file/ext.zip","file/other.zip"]`
	if !strings.Contains(opts, want) {
		t.Fatalf("options %q want %s", opts, want)
	}
}

func installedBoth(t *testing.T) (*runEnv, string, RunOptions) {
	t.Helper()
	e := newRunEnv(t)
	e.standardPack()
	mc := newMC(t, true, true)
	writeServersFixture(t, filepath.Join(mc, "servers.dat"), []testServer{{"name": "เพื่อน", "ip": "friend.example:25565"}}, nil)
	os.MkdirAll(filepath.Join(mc, "mods"), 0o755)
	os.WriteFile(filepath.Join(mc, "mods", "mine.jar"), []byte("mine"), 0o644)
	o := e.opts(mc)
	mustRun(t, o)
	return e, mc, o
}

func TestUninstallLeavesOthers(t *testing.T) {
	_, mc, o := installedBoth(t)
	p := NewPaths(mc)
	if err := Uninstall(o); err != nil {
		t.Fatal(err)
	}
	if exists(p.PackDir) || exists(filepath.Join(mc, "versions", VersionID)) {
		t.Fatal("pack dir or version left")
	}
	profiles := profileKeys(t, filepath.Join(mc, "launcher_profiles.json"))
	if profiles[ProfileKey] != nil || profiles["abc123"] == nil || profiles["def456"] == nil {
		t.Fatalf("profiles %v", profiles)
	}
	strictEqual(t, serverList(t, filepath.Join(mc, "servers.dat")), []string{"เพื่อน|friend.example:25565"})
	if string(read(t, filepath.Join(mc, "mods", "mine.jar"))) != "mine" {
		t.Fatal("friend mod lost")
	}
	if exists(filepath.Join(mc, "resourcepacks", "fa.zip")) || exists(filepath.Join(mc, "resourcepacks", "ext.zip")) {
		t.Fatal("our resource packs left behind")
	}
	if !exists(filepath.Join(mc, "launcher_profiles.json")) || !exists(filepath.Join(mc, "TlauncherProfiles.json")) {
		t.Fatal("launcher files removed")
	}
}

func TestUninstallTwiceKeepsReplacedPack(t *testing.T) {
	_, mc, o := installedBoth(t)
	custom := filepath.Join(mc, "resourcepacks", "ext.zip")
	if err := os.WriteFile(custom, []byte("friend-version"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(o); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(o); err != nil {
		t.Fatalf("second uninstall: %v", err)
	}
	if string(read(t, custom)) != "friend-version" {
		t.Fatal("friend-replaced resource pack was deleted")
	}
	if exists(filepath.Join(mc, "resourcepacks", "fa.zip")) {
		t.Fatal("untouched pack should be removed")
	}
}

func TestUninstallNeverInstalled(t *testing.T) {
	mc := newMC(t, true, false)
	e := newRunEnv(t)
	if err := Uninstall(e.opts(mc)); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(e.opts(filepath.Join(t.TempDir(), "missing"))); err != nil {
		t.Fatal(err)
	}
}

func TestUninstallRefusesWhileLauncherRunning(t *testing.T) {
	_, mc, o := installedBoth(t)
	stubRunning(t, true)
	err := Uninstall(o)
	if err == nil || userCode(t, err) != CodeLauncherRunning {
		t.Fatalf("got %v", err)
	}
	if !exists(NewPaths(mc).PackDir) {
		t.Fatal("nothing may be removed while the launcher runs")
	}
}
