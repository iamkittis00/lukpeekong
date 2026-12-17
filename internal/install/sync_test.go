package install

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
)

func init() {
	retryBackoff = time.Millisecond
}

func sum(b []byte) string {
	h := sha512.Sum512(b)
	return hex.EncodeToString(h[:])
}

type fixture struct {
	srv      *httptest.Server
	requests atomic.Int64
	content  map[string][]byte
}

func newFixture(t *testing.T, content map[string][]byte) *fixture {
	t.Helper()
	f := &fixture{content: content}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		b, ok := f.content[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixture) file(path, urlPath string, body []byte) manifest.File {
	return manifest.File{Slug: urlPath, Path: path, URL: f.srv.URL + urlPath, SHA512: sum(body), Side: manifest.SideBoth, Size: int64(len(body))}
}

func newState() *State {
	return &State{Files: map[string]string{}}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func userCode(t *testing.T, err error) string {
	t.Helper()
	var ue *UserError
	if !errors.As(err, &ue) {
		t.Fatalf("not a UserError: %v", err)
	}
	return ue.Code
}

func noParts(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Fatalf("leftover %s", e.Name())
		}
	}
}

func TestSyncDownloadsAndVerifies(t *testing.T) {
	a, b := []byte("alpha-jar"), []byte("beta-jar")
	fx := newFixture(t, map[string][]byte{"/a": a, "/b": b})
	mods := filepath.Join(t.TempDir(), "packmods")
	files := []manifest.File{fx.file("mods/a.jar", "/a", a), fx.file("mods/b.jar", "/b", b)}
	st := newState()
	var last Progress
	err := SyncFiles(context.Background(), fx.srv.Client(), files, Targets{ModsDir: mods}, st, func(p Progress) { last = p })
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, filepath.Join(mods, "a.jar")), a) || !bytes.Equal(read(t, filepath.Join(mods, "b.jar")), b) {
		t.Fatal("content mismatch")
	}
	if len(st.Files) != 2 || st.Files[filepath.Join(mods, "a.jar")] != sum(a) {
		t.Fatalf("state: %v", st.Files)
	}
	if last.Done != 2 || last.Total != 2 {
		t.Fatalf("progress: %+v", last)
	}
	noParts(t, mods)
}

func TestSyncSkipsExisting(t *testing.T) {
	a := []byte("alpha-jar")
	fx := newFixture(t, map[string][]byte{"/a": a})
	mods := filepath.Join(t.TempDir(), "packmods")
	files := []manifest.File{fx.file("mods/a.jar", "/a", a)}
	st := newState()
	tg := Targets{ModsDir: mods}
	if err := SyncFiles(context.Background(), fx.srv.Client(), files, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	before := fx.requests.Load()
	var done int
	if err := SyncFiles(context.Background(), fx.srv.Client(), files, tg, st, func(p Progress) { done = p.Done }); err != nil {
		t.Fatal(err)
	}
	if fx.requests.Load() != before {
		t.Fatalf("requests grew from %d to %d", before, fx.requests.Load())
	}
	if done != 1 {
		t.Fatalf("done %d", done)
	}
}

func TestSyncHashMismatch(t *testing.T) {
	fx := newFixture(t, map[string][]byte{"/a": []byte("tampered")})
	mods := filepath.Join(t.TempDir(), "packmods")
	files := []manifest.File{fx.file("mods/a.jar", "/a", []byte("expected"))}
	st := newState()
	err := SyncFiles(context.Background(), fx.srv.Client(), files, Targets{ModsDir: mods}, st, nil)
	if userCode(t, err) != CodeHashMismatch {
		t.Fatalf("err: %v", err)
	}
	if exists(filepath.Join(mods, "a.jar")) {
		t.Fatal("dest exists")
	}
	noParts(t, mods)
	if fx.requests.Load() != 1 {
		t.Fatalf("hash mismatch retried: %d requests", fx.requests.Load())
	}
	if len(st.Files) != 0 {
		t.Fatalf("state: %v", st.Files)
	}
}

func TestSyncInterrupted(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 100000)
	var healthy atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if healthy.Load() {
			w.Write(body)
			return
		}
		w.Header().Set("Content-Length", "100000")
		w.Write(body[:1000])
		w.(http.Flusher).Flush()
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	}))
	defer srv.Close()
	mods := filepath.Join(t.TempDir(), "packmods")
	files := []manifest.File{{Slug: "a", Path: "mods/a.jar", URL: srv.URL + "/a", SHA512: sum(body), Side: manifest.SideBoth, Size: int64(len(body))}}
	st := newState()
	tg := Targets{ModsDir: mods}
	err := SyncFiles(context.Background(), srv.Client(), files, tg, st, nil)
	if userCode(t, err) != CodeNoNetwork {
		t.Fatalf("err: %v", err)
	}
	if exists(filepath.Join(mods, "a.jar")) {
		t.Fatal("half file left")
	}
	noParts(t, mods)
	healthy.Store(true)
	if err := SyncFiles(context.Background(), srv.Client(), files, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, filepath.Join(mods, "a.jar")), body) {
		t.Fatal("content mismatch")
	}
}

func TestSyncRetriesServerErrorThenSucceeds(t *testing.T) {
	body := []byte("ok-jar")
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		w.Write(body)
	}))
	defer srv.Close()
	mods := filepath.Join(t.TempDir(), "packmods")
	files := []manifest.File{{Slug: "a", Path: "mods/a.jar", URL: srv.URL, SHA512: sum(body), Side: manifest.SideBoth}}
	if err := SyncFiles(context.Background(), srv.Client(), files, Targets{ModsDir: mods}, newState(), nil); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls %d", calls.Load())
	}
}

func TestSyncNotFoundNotRetried(t *testing.T) {
	fx := newFixture(t, map[string][]byte{})
	files := []manifest.File{fx.file("mods/a.jar", "/missing", []byte("x"))}
	err := SyncFiles(context.Background(), fx.srv.Client(), files, Targets{ModsDir: t.TempDir()}, newState(), nil)
	if userCode(t, err) != CodeNoNetwork {
		t.Fatalf("err: %v", err)
	}
	if fx.requests.Load() != 1 {
		t.Fatalf("requests %d", fx.requests.Load())
	}
}

func TestSyncRemovesStale(t *testing.T) {
	keep, fresh := []byte("keep"), []byte("fresh")
	fx := newFixture(t, map[string][]byte{"/k": keep, "/f": fresh})
	mods := filepath.Join(t.TempDir(), "packmods")
	tg := Targets{ModsDir: mods}
	st := newState()
	oldFiles := []manifest.File{fx.file("mods/keep.jar", "/k", keep), fx.file("mods/old.jar", "/k", keep)}
	if err := SyncFiles(context.Background(), fx.srv.Client(), oldFiles, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(mods, "mine.jar")
	if err := os.WriteFile(userFile, []byte("friend"), 0o644); err != nil {
		t.Fatal(err)
	}
	newFiles := []manifest.File{fx.file("mods/keep.jar", "/k", keep), fx.file("mods/fresh.jar", "/f", fresh)}
	if err := SyncFiles(context.Background(), fx.srv.Client(), newFiles, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(mods, "old.jar")) {
		t.Fatal("stale file not removed")
	}
	if !exists(userFile) || !exists(filepath.Join(mods, "keep.jar")) || !exists(filepath.Join(mods, "fresh.jar")) {
		t.Fatal("wrong file removed")
	}
	if _, ok := st.Files[filepath.Join(mods, "old.jar")]; ok {
		t.Fatal("stale still in state")
	}
}

func TestSyncStaleKeptWhenDownloadFails(t *testing.T) {
	old := []byte("old")
	fx := newFixture(t, map[string][]byte{"/o": old})
	mods := filepath.Join(t.TempDir(), "packmods")
	tg := Targets{ModsDir: mods}
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/old.jar", "/o", old)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	next := []manifest.File{fx.file("mods/new.jar", "/gone", []byte("new"))}
	if err := SyncFiles(context.Background(), fx.srv.Client(), next, tg, st, nil); err == nil {
		t.Fatal("want error")
	}
	if !exists(filepath.Join(mods, "old.jar")) {
		t.Fatal("old removed although new failed")
	}
	if _, ok := st.Files[filepath.Join(mods, "old.jar")]; !ok {
		t.Fatal("old dropped from state")
	}
}

func TestSyncStaleOutsideTargetsNotDeleted(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "options.txt")
	if err := os.WriteFile(victim, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	mods := filepath.Join(root, "packmods")
	st := &State{Files: map[string]string{victim: "x", filepath.Join(mods, "sub", "x.jar"): "y"}}
	if err := SyncFiles(context.Background(), http.DefaultClient, nil, Targets{ModsDir: mods}, st, nil); err != nil {
		t.Fatal(err)
	}
	if !exists(victim) {
		t.Fatal("file outside targets deleted")
	}
}

func TestSyncResourcePackToAllDirs(t *testing.T) {
	pack := []byte("zip-bytes")
	fx := newFixture(t, map[string][]byte{"/p": pack})
	root := t.TempDir()
	d1, d2 := filepath.Join(root, "one", "resourcepacks"), filepath.Join(root, "two", "resourcepacks")
	st := newState()
	files := []manifest.File{fx.file("resourcepacks/p.zip", "/p", pack)}
	if err := SyncFiles(context.Background(), fx.srv.Client(), files, Targets{ModsDir: filepath.Join(root, "m"), ResourcePackDirs: []string{d1, d2}}, st, nil); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{d1, d2} {
		if !bytes.Equal(read(t, filepath.Join(d, "p.zip")), pack) {
			t.Fatalf("missing in %s", d)
		}
	}
	if len(st.Files) != 2 {
		t.Fatalf("state: %v", st.Files)
	}
}

func TestSyncThaiPath(t *testing.T) {
	a := []byte("alpha")
	fx := newFixture(t, map[string][]byte{"/a": a})
	mods := filepath.Join(t.TempDir(), "สมชาย ใจดี", ".minecraft", "lukpeekong", "packmods")
	files := []manifest.File{fx.file("mods/a b.jar", "/a", a)}
	if err := SyncFiles(context.Background(), fx.srv.Client(), files, Targets{ModsDir: mods}, newState(), nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, filepath.Join(mods, "a b.jar")), a) {
		t.Fatal("content mismatch")
	}
}

func TestSyncSkipsServerSide(t *testing.T) {
	a := []byte("alpha")
	fx := newFixture(t, map[string][]byte{"/a": a})
	mods := filepath.Join(t.TempDir(), "packmods")
	f := fx.file("mods/a.jar", "/a", a)
	f.Side = manifest.SideServer
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{f}, Targets{ModsDir: mods}, st, nil); err != nil {
		t.Fatal(err)
	}
	if fx.requests.Load() != 0 || exists(filepath.Join(mods, "a.jar")) || len(st.Files) != 0 {
		t.Fatal("server-side file was installed")
	}
}

func TestSyncRejectsUnsafePaths(t *testing.T) {
	a := []byte("alpha")
	fx := newFixture(t, map[string][]byte{"/a": a})
	bad := []string{
		"mods/../evil.jar",
		"mods/sub/evil.jar",
		"mods/..",
		"mods/",
		"mods/a\\b.jar",
		"mods/C:evil.jar",
		"config/x.jar",
		"resourcepacks/../x.zip",
	}
	for _, p := range bad {
		root := t.TempDir()
		err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file(p, "/a", a)}, Targets{ModsDir: filepath.Join(root, "m"), ResourcePackDirs: []string{filepath.Join(root, "r")}}, newState(), nil)
		if userCode(t, err) != CodeManifestInvalid {
			t.Fatalf("%q: %v", p, err)
		}
	}
	if fx.requests.Load() != 0 {
		t.Fatal("downloaded despite invalid path")
	}
}

func TestSyncModsOverwriteResourcePackFriendFileKept(t *testing.T) {
	newMod, newPack := []byte("new-mod"), []byte("new-pack")
	fx := newFixture(t, map[string][]byte{"/m": newMod, "/p": newPack})
	root := t.TempDir()
	mods, packs := filepath.Join(root, "packmods"), filepath.Join(root, "resourcepacks")
	for _, d := range []string{mods, packs} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(mods, "m.jar"), []byte("stale-mod"), 0o644)
	os.WriteFile(filepath.Join(packs, "p.zip"), []byte("friend-pack"), 0o644)
	st := newState()
	files := []manifest.File{fx.file("mods/m.jar", "/m", newMod), fx.file("resourcepacks/p.zip", "/p", newPack)}
	if err := SyncFiles(context.Background(), fx.srv.Client(), files, Targets{ModsDir: mods, ResourcePackDirs: []string{packs}}, st, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, filepath.Join(mods, "m.jar")), newMod) {
		t.Fatal("mod not overwritten")
	}
	if string(read(t, filepath.Join(packs, "p.zip"))) != "friend-pack" {
		t.Fatal("friend resource pack overwritten")
	}
	if _, ok := st.Files[filepath.Join(packs, "p.zip")]; ok {
		t.Fatal("friend file recorded in state")
	}
}

func TestSyncTrackedResourcePackUpdated(t *testing.T) {
	v1, v2 := []byte("v1"), []byte("v2")
	fx := newFixture(t, map[string][]byte{"/p1": v1, "/p2": v2})
	packs := filepath.Join(t.TempDir(), "resourcepacks")
	tg := Targets{ModsDir: filepath.Join(t.TempDir(), "m"), ResourcePackDirs: []string{packs}}
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("resourcepacks/p.zip", "/p1", v1)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("resourcepacks/p.zip", "/p2", v2)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, filepath.Join(packs, "p.zip")), v2) {
		t.Fatal("tracked pack not updated")
	}
}

func TestSyncCancelledLeavesNoPart(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()
	mods := filepath.Join(t.TempDir(), "packmods")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	files := []manifest.File{{Slug: "a", Path: "mods/a.jar", URL: srv.URL, SHA512: sum([]byte("z")), Side: manifest.SideBoth}}
	err := SyncFiles(ctx, srv.Client(), files, Targets{ModsDir: mods}, newState(), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err: %v", err)
	}
	noParts(t, mods)
}

func TestSyncLocalWriteFailureNotRetriedNorNoNetwork(t *testing.T) {
	a := []byte("alpha")
	fx := newFixture(t, map[string][]byte{"/a": a})
	mods := filepath.Join(t.TempDir(), "packmods")
	if err := os.MkdirAll(filepath.Join(mods, "a.jar.part"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("mods/a.jar", "/a", a)}, Targets{ModsDir: mods}, newState(), nil)
	if err == nil {
		t.Fatal("want error")
	}
	var ue *UserError
	if errors.As(err, &ue) && ue.Code == CodeNoNetwork {
		t.Fatalf("local error coded no-network: %v", err)
	}
	if fx.requests.Load() != 1 {
		t.Fatalf("retried: %d requests", fx.requests.Load())
	}
}

func TestSyncStaleResourcePackReplacedByFriendKept(t *testing.T) {
	pack := []byte("pack-v1")
	fx := newFixture(t, map[string][]byte{"/p": pack})
	root := t.TempDir()
	packs := filepath.Join(root, "resourcepacks")
	tg := Targets{ModsDir: filepath.Join(root, "m"), ResourcePackDirs: []string{packs}}
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("resourcepacks/p.zip", "/p", pack)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(packs, "p.zip")
	if err := os.WriteFile(dest, []byte("friend-own"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SyncFiles(context.Background(), fx.srv.Client(), nil, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if string(read(t, dest)) != "friend-own" {
		t.Fatal("friend file deleted")
	}
	if _, ok := st.Files[dest]; ok {
		t.Fatal("entry still in state")
	}
}

func TestSyncStaleResourcePackUnchangedRemoved(t *testing.T) {
	pack := []byte("pack-v1")
	fx := newFixture(t, map[string][]byte{"/p": pack})
	root := t.TempDir()
	packs := filepath.Join(root, "resourcepacks")
	tg := Targets{ModsDir: filepath.Join(root, "m"), ResourcePackDirs: []string{packs}}
	st := newState()
	if err := SyncFiles(context.Background(), fx.srv.Client(), []manifest.File{fx.file("resourcepacks/p.zip", "/p", pack)}, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if err := SyncFiles(context.Background(), fx.srv.Client(), nil, tg, st, nil); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(packs, "p.zip")) || len(st.Files) != 0 {
		t.Fatal("pack-owned stale file not removed")
	}
}
