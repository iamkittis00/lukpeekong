package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
	"github.com/iamkittis00/lukpeekong/internal/modrinth"
	"github.com/iamkittis00/lukpeekong/internal/pack"
)

const (
	sourcePath    = "pack/source.json"
	lockPath      = "pack/lock.json"
	overridesPath = "pack/overrides"
	loaderMetaURL = "https://meta.fabricmc.net/v2/versions/loader/1.21.1"
	installerName = "LukPeeKong-Setup.exe"
)

type Lock struct {
	FabricLoader string          `json:"fabricLoader"`
	Files        []manifest.File `json:"files"`
}

type recorder struct {
	inner *modrinth.Client
	seen  map[string]*modrinth.Version
}

func (r *recorder) LatestVersion(ctx context.Context, slug, mc string, loaders []string) (*modrinth.Version, error) {
	v, err := r.inner.LatestVersion(ctx, slug, mc, loaders)
	if err == nil {
		r.seen[slug] = v
	}
	return v, err
}

func (r *recorder) ProjectSlug(ctx context.Context, id string) (string, error) {
	return r.inner.ProjectSlug(ctx, id)
}

func (r *recorder) VersionProject(ctx context.Context, id string) (string, error) {
	return r.inner.VersionProject(ctx, id)
}

func pickStableLoader(r io.Reader) (string, error) {
	var entries []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := json.NewDecoder(r).Decode(&entries); err != nil {
		return "", fmt.Errorf("อ่านรายการ Fabric loader ไม่ได้: %w", err)
	}
	for _, e := range entries {
		if e.Loader.Stable && e.Loader.Version != "" {
			return e.Loader.Version, nil
		}
	}
	return "", errors.New("ไม่พบ Fabric loader รุ่น stable")
}

func fetchStableLoader(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, loaderMetaURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "lukpeekong-pack/1.0")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("meta.fabricmc.net ตอบ %d", resp.StatusCode)
	}
	return pickStableLoader(resp.Body)
}

func readSource(path string) (pack.Source, error) {
	var src pack.Source
	b, err := os.ReadFile(path)
	if err != nil {
		return src, err
	}
	if err := json.Unmarshal(b, &src); err != nil {
		return src, fmt.Errorf("อ่าน %s ไม่ได้: %w", path, err)
	}
	return src, nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func resolve() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	src, err := readSource(sourcePath)
	if err != nil {
		return err
	}
	rec := &recorder{inner: modrinth.New(), seen: map[string]*modrinth.Version{}}
	files, err := pack.Resolve(ctx, rec, src)
	if err != nil {
		return err
	}
	loader, err := fetchStableLoader(ctx)
	if err != nil {
		return err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Slug < files[j].Slug })
	for _, f := range files {
		v := rec.seen[f.Slug]
		if v == nil {
			fmt.Fprintf(os.Stderr, "%s\t-\t-\t%s\n", f.Slug, f.Side)
			continue
		}
		mark := ""
		if v.VersionType != "release" {
			mark = "\t!!! NON-RELEASE"
		}
		fmt.Fprintf(os.Stderr, "%s\t%s\t%s\t%s%s\n", f.Slug, v.VersionNumber, v.VersionType, f.Side, mark)
	}
	fmt.Fprintf(os.Stderr, "fabricLoader\t%s\n", loader)
	return writeJSON(lockPath, Lock{FabricLoader: loader, Files: files})
}

func buildOverridesZip(dir string) ([]byte, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() == ".keep" {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil {
			return nil, err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func emit(src pack.Source, lock Lock, overridesDir, outDir, baseURL, installerVersion string) error {
	if lock.FabricLoader == "" {
		return errors.New("lock.json ไม่มี fabricLoader ให้รัน -resolve ก่อน")
	}
	base := strings.TrimRight(baseURL, "/")
	zb, err := buildOverridesZip(overridesDir)
	if err != nil {
		return err
	}
	sum := sha512.Sum512(zb)
	m := manifest.Manifest{
		PackVersion:         src.PackVersion,
		Minecraft:           src.Minecraft,
		FabricLoader:        lock.FabricLoader,
		InstallerMinVersion: installerVersion,
		InstallerURL:        base + "/" + installerName,
		Server:              src.Server,
		Files:               lock.Files,
		Overrides: manifest.Overrides{
			URL:    base + "/overrides.zip",
			SHA512: hex.EncodeToString(sum[:]),
			Size:   int64(len(zb)),
		},
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "overrides.zip"), zb, 0o644); err != nil {
		return err
	}
	return writeJSON(filepath.Join(outDir, "manifest.json"), m)
}

func runEmit(outDir, baseURL, installerVersion string) error {
	if baseURL == "" || installerVersion == "" {
		return errors.New("ต้องระบุ -base-url และ -installer-version")
	}
	src, err := readSource(sourcePath)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(lockPath)
	if err != nil {
		return err
	}
	var lock Lock
	if err := json.Unmarshal(b, &lock); err != nil {
		return fmt.Errorf("อ่าน %s ไม่ได้: %w", lockPath, err)
	}
	return emit(src, lock, overridesPath, outDir, baseURL, installerVersion)
}

func main() {
	doResolve := flag.Bool("resolve", false, "ดึงเวอร์ชันจาก Modrinth แล้วเขียน pack/lock.json")
	emitDir := flag.String("emit", "", "โฟลเดอร์ที่จะเขียน manifest.json และ overrides.zip")
	baseURL := flag.String("base-url", "", "URL ฐานของไฟล์ release")
	installerVersion := flag.String("installer-version", "", "รุ่นตัวติดตั้งขั้นต่ำ")
	flag.Parse()
	var err error
	switch {
	case *doResolve:
		err = resolve()
	case *emitDir != "":
		err = runEmit(*emitDir, *baseURL, *installerVersion)
	default:
		err = errors.New("ใช้ -resolve หรือ -emit <โฟลเดอร์>")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
