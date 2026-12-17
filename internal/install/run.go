package install

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
)

const (
	maxManifestSize  = 1 << 20
	freshAnimSlug    = "fresh-animations"
	userAgent        = "lukpeekong-pack/1.0"
	versionsDirName  = "versions"
	resourcePacksDir = "resourcepacks"
)

var launcherRunning = detectLauncherRunning

type RunOptions struct {
	MinecraftDir     string
	ManifestURL      string
	FabricMetaURL    string
	InstallerVersion string
	TLauncherDir     string
	HTTP             *http.Client
	Log              *slog.Logger
}

type Result struct {
	PackVersion       int
	Launchers         Launchers
	InstallerOutdated bool
	InstallerURL      string
}

func (o RunOptions) logger() *slog.Logger {
	if o.Log != nil {
		return o.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func (o RunOptions) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}}
}

func checkMinecraftDir(dir string) error {
	if dir == "" {
		return &UserError{Code: CodeNoMinecraft, Err: errors.New("minecraft dir not set")}
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return &UserError{Code: CodeNoMinecraft, Err: fmt.Errorf("minecraft dir not found: %s", dir)}
	}
	return nil
}

func ensureLauncherClosed(l Launchers) error {
	if len(l.OfficialProfileFiles) > 0 && launcherRunning() {
		return &UserError{Code: CodeLauncherRunning, Err: errors.New("minecraft launcher is running")}
	}
	return nil
}

func fetchLimited(ctx context.Context, hc *http.Client, url string, limit int64, label string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("%s url: %w", label, err)}
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &UserError{Code: CodeNoNetwork, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &UserError{Code: CodeNoNetwork, Err: fmt.Errorf("%s http status %d", label, resp.StatusCode)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &UserError{Code: CodeNoNetwork, Err: err}
	}
	if int64(len(data)) > limit {
		return nil, &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("%s too large", label)}
	}
	return data, nil
}

func fetchManifest(ctx context.Context, hc *http.Client, url string) (*manifest.Manifest, error) {
	data, err := fetchLimited(ctx, hc, url, maxManifestSize, "manifest")
	if err != nil {
		return nil, err
	}
	m, err := manifest.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, &UserError{Code: CodeManifestInvalid, Err: err}
	}
	if m.FabricLoader == "" {
		return nil, &UserError{Code: CodeManifestInvalid, Err: errors.New("fabricLoader is empty")}
	}
	return m, nil
}

func dedupeFold(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		dup := false
		for _, o := range out {
			if strings.EqualFold(d, o) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, d)
		}
	}
	return out
}

func removeStrayParts(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), partSuffix) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func pruneUnlistedMods(dir string, files []manifest.File, log *slog.Logger) {
	wanted := map[string]bool{}
	for _, f := range files {
		if strings.HasPrefix(f.Path, modsPrefix) {
			wanted[strings.ToLower(path.Base(f.Path))] = true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || wanted[strings.ToLower(e.Name())] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			log.Warn("remove unlisted mod failed", "file", e.Name(), "error", err)
			continue
		}
		log.Info("removed unlisted mod", "file", e.Name())
	}
}

func orderedPackNames(files []manifest.File) []string {
	var first, rest []string
	for _, f := range files {
		if !strings.HasPrefix(f.Path, packsPrefix) {
			continue
		}
		name := path.Base(f.Path)
		if f.Slug == freshAnimSlug {
			first = append(first, name)
		} else {
			rest = append(rest, name)
		}
	}
	return append(first, rest...)
}

func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || p != strconv.Itoa(n) {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func installerOutdated(have, min string, log *slog.Logger) bool {
	if min == "" {
		return false
	}
	h, okH := parseVersion(have)
	m, okM := parseVersion(min)
	if !okH || !okM {
		if log != nil {
			log.Warn("installer version not comparable", "installer", have, "minimum", min)
		}
		return false
	}
	for i := range h {
		if h[i] != m[i] {
			return h[i] < m[i]
		}
	}
	return false
}

func Run(ctx context.Context, o RunOptions, progress func(Progress)) (Result, error) {
	log := o.logger()
	var res Result
	if err := checkMinecraftDir(o.MinecraftDir); err != nil {
		return res, err
	}
	hc := o.client()
	log.Info("fetching manifest", "url", o.ManifestURL)
	m, err := fetchManifest(ctx, hc, o.ManifestURL)
	if err != nil {
		return res, err
	}
	res.PackVersion = m.PackVersion
	res.InstallerURL = m.InstallerURL

	p := NewPaths(o.MinecraftDir)
	launchers := DetectLaunchers(o.MinecraftDir, o.TLauncherDir)
	res.Launchers = launchers
	log.Info("launchers detected", "official", len(launchers.OfficialProfileFiles), "tlauncher", launchers.TLauncher)
	if err := ensureLauncherClosed(launchers); err != nil {
		return res, err
	}

	files := m.ForClient()
	removeStrayParts(p.PackModsDir)
	st, err := LoadState(p)
	if err != nil {
		log.Warn("state unreadable, starting clean", "error", err)
		st = State{Files: map[string]string{}}
		pruneUnlistedMods(p.PackModsDir, files, log)
	}

	log.Info("writing fabric version", "loader", m.FabricLoader)
	profile, err := FetchFabricProfile(ctx, hc, o.FabricMetaURL, m.Minecraft, m.FabricLoader)
	if err != nil {
		return res, err
	}
	if err := WriteFabricVersion(p, profile); err != nil {
		return res, err
	}
	for _, f := range launchers.OfficialProfileFiles {
		log.Info("upserting launcher profile", "file", f)
		if err := UpsertLauncherProfile(f, p); err != nil {
			return res, err
		}
	}

	packDirs := []string{filepath.Join(p.PackDir, resourcePacksDir)}
	gameDirs := []string{p.PackDir}
	if launchers.TLauncher {
		packDirs = append(packDirs, filepath.Join(p.MinecraftDir, resourcePacksDir))
		gameDirs = append(gameDirs, p.MinecraftDir)
	}
	targets := Targets{ModsDir: p.PackModsDir, ResourcePackDirs: dedupeFold(packDirs)}

	log.Info("syncing files", "count", len(files))
	syncErr := SyncFiles(ctx, hc, files, targets, &st, progress)
	if saveErr := SaveState(p, st); saveErr != nil {
		log.Warn("save state failed", "error", saveErr)
		if syncErr == nil {
			return res, fsError(saveErr)
		}
	}
	if syncErr != nil {
		return res, syncErr
	}

	failed := func(err error) (Result, error) {
		if saveErr := SaveState(p, st); saveErr != nil {
			log.Warn("save state failed", "error", saveErr)
		}
		return res, err
	}

	if m.Overrides.URL != "" && !strings.EqualFold(m.Overrides.SHA512, st.OverridesSHA512) {
		log.Info("applying overrides")
		data, err := fetchLimited(ctx, hc, m.Overrides.URL, maxOverridesSize, "overrides")
		if err != nil {
			return failed(err)
		}
		sumBytes := sha512.Sum512(data)
		got := hex.EncodeToString(sumBytes[:])
		if !strings.EqualFold(got, m.Overrides.SHA512) {
			return failed(&UserError{Code: CodeHashMismatch, Err: errors.New("overrides.zip")})
		}
		if err := ApplyOverrides(data, gameDirs); err != nil {
			return failed(err)
		}
		st.OverridesSHA512 = strings.ToLower(m.Overrides.SHA512)
	}

	if names := orderedPackNames(files); len(names) > 0 {
		for _, dir := range gameDirs {
			log.Info("enabling resource packs", "dir", dir)
			if err := EnsureResourcePacks(filepath.Join(dir, "options.txt"), names); err != nil {
				return failed(err)
			}
		}
	}

	if m.Server.Address != "" {
		name := m.Server.Name
		if name == "" {
			name = DisplayName
		}
		for _, dir := range gameDirs {
			log.Info("upserting server entry", "dir", dir)
			if err := UpsertServer(filepath.Join(dir, "servers.dat"), name, m.Server.Address, st.ServerAddress); err != nil {
				return failed(err)
			}
		}
		st.ServerAddress = m.Server.Address
	}

	st.PackVersion = m.PackVersion
	st.FirstInstallDone = true
	if err := SaveState(p, st); err != nil {
		return res, fsError(err)
	}

	res.InstallerOutdated = installerOutdated(o.InstallerVersion, m.InstallerMinVersion, log)
	log.Info("run complete", "packVersion", m.PackVersion, "installerOutdated", res.InstallerOutdated)
	return res, nil
}

func Uninstall(o RunOptions) error {
	log := o.logger()
	if o.MinecraftDir == "" {
		return &UserError{Code: CodeNoMinecraft, Err: errors.New("minecraft dir not set")}
	}
	if info, err := os.Stat(o.MinecraftDir); err != nil || !info.IsDir() {
		log.Info("minecraft dir missing, nothing to uninstall")
		return nil
	}
	p := NewPaths(o.MinecraftDir)
	launchers := DetectLaunchers(o.MinecraftDir, o.TLauncherDir)
	if err := ensureLauncherClosed(launchers); err != nil {
		return err
	}

	var first error
	keep := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}

	st, err := LoadState(p)
	if err != nil {
		log.Warn("state unreadable, skipping state-based cleanup", "error", err)
		st = State{Files: map[string]string{}}
	}

	for _, f := range launchers.OfficialProfileFiles {
		log.Info("removing launcher profile", "file", f)
		keep(RemoveLauncherProfile(f))
	}

	log.Info("removing fabric version")
	keep(removeAllChecked(filepath.Join(p.MinecraftDir, versionsDirName, VersionID)))

	packsDir := filepath.Join(p.MinecraftDir, resourcePacksDir)
	for dest, want := range st.Files {
		if !insideAny([]string{packsDir}, dest) {
			continue
		}
		got, err := hashFile(dest)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				keep(fsError(err))
			}
			continue
		}
		if got != want {
			log.Info("keeping changed resource pack", "file", dest)
			continue
		}
		log.Info("removing resource pack", "file", dest)
		if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
			keep(fsError(err))
		}
	}

	if st.ServerAddress != "" {
		log.Info("removing server entry")
		keep(RemoveServer(filepath.Join(p.MinecraftDir, "servers.dat"), st.ServerAddress))
	}

	log.Info("removing pack dir", "dir", p.PackDir)
	keep(removeAllChecked(p.PackDir))
	return first
}

func removeAllChecked(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return fsError(err)
	}
	return nil
}
