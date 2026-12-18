package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/iamkittis00/lukpeekong/internal/install"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	manifestURL         = "https://github.com/iamkittis00/lukpeekong/releases/latest/download/manifest.json"
	fabricMetaURL       = "https://meta.fabricmc.net"
	defaultInstallerURL = "https://github.com/iamkittis00/lukpeekong/releases/latest/download/LukPeeKong-Setup.exe"
	logFileName         = "installer.log"
	maxLogSize          = 1 << 20
	progressEventName   = "progress"
	progressGap         = 100 * time.Millisecond
	fallbackLogName     = "lukpeekong-installer.log"
	codeUnknown         = "unknown"
	codeBusy            = "busy"
	codeNoLauncher      = "no-launcher"
)

var version = "dev"

type DetectResult struct {
	MinecraftDir string `json:"minecraftDir"`
	Official     bool   `json:"official"`
	TLauncher    bool   `json:"tlauncher"`
	Installed    bool   `json:"installed"`
	PackVersion  int    `json:"packVersion"`
}

type InstallResult struct {
	PackVersion       int    `json:"packVersion"`
	Official          bool   `json:"official"`
	TLauncher         bool   `json:"tlauncher"`
	InstallerOutdated bool   `json:"installerOutdated"`
	InstallerURL      string `json:"installerUrl"`
}

type ProgressEvent struct {
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Current string `json:"current"`
}

type codeError struct {
	code string
}

func (e *codeError) Error() string {
	return e.code
}

func errorCode(err error) string {
	var ce *codeError
	if errors.As(err, &ce) {
		return ce.code
	}
	var ue *install.UserError
	if errors.As(err, &ue) && ue.Code != "" {
		return ue.Code
	}
	return codeUnknown
}

func formatError(err error) any {
	data, merr := json.Marshal(struct {
		Code string `json:"code"`
	}{Code: errorCode(err)})
	if merr != nil {
		return `{"code":"unknown"}`
	}
	return string(data)
}

type throttle struct {
	mu   sync.Mutex
	now  func() time.Time
	gap  time.Duration
	last time.Time
	sent bool
	emit func(ProgressEvent)
}

func newThrottle(now func() time.Time, gap time.Duration, emit func(ProgressEvent)) *throttle {
	return &throttle{now: now, gap: gap, emit: emit}
}

func (t *throttle) progress(p install.Progress) {
	t.mu.Lock()
	defer t.mu.Unlock()
	at := t.now()
	final := p.Total > 0 && p.Done >= p.Total
	if !final && t.sent && at.Sub(t.last) < t.gap {
		return
	}
	t.sent = true
	t.last = at
	t.emit(ProgressEvent{Done: p.Done, Total: p.Total, Current: p.Current})
}

type App struct {
	ctx          context.Context
	op           sync.Mutex
	dirMu        sync.Mutex
	minecraftDir string
	tlauncherDir string
	run          func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error)
	uninstall    func(install.RunOptions) error
	emit         func(ProgressEvent)
	pickDir      func(string) (string, error)
	openFolder   func(string) error
	now          func() time.Time
	fallbackLog  string
}

func NewApp() *App {
	a := &App{
		ctx:         context.Background(),
		run:         install.Run,
		uninstall:   install.Uninstall,
		openFolder:  openInExplorer,
		now:         time.Now,
		fallbackLog: filepath.Join(os.TempDir(), fallbackLogName),
	}
	if base, err := os.UserConfigDir(); err == nil {
		a.tlauncherDir = filepath.Join(base, ".tlauncher")
	}
	a.emit = func(e ProgressEvent) {
		runtime.EventsEmit(a.ctx, progressEventName, e)
	}
	a.pickDir = func(def string) (string, error) {
		return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
			Title:            "เลือกโฟลเดอร์ .minecraft",
			DefaultDirectory: existingParent(def),
		})
	}
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) dir() string {
	a.dirMu.Lock()
	defer a.dirMu.Unlock()
	if a.minecraftDir == "" {
		if d, err := install.DefaultMinecraftDir(); err == nil {
			a.minecraftDir = d
		}
	}
	return a.minecraftDir
}

func (a *App) setDir(d string) {
	a.dirMu.Lock()
	defer a.dirMu.Unlock()
	a.minecraftDir = d
}

func isDir(p string) bool {
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func existingParent(p string) string {
	for p != "" {
		if isDir(p) {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return ""
		}
		p = parent
	}
	return ""
}

func (a *App) Detect() DetectResult {
	var res DetectResult
	d := a.dir()
	if !isDir(d) {
		return res
	}
	res.MinecraftDir = d
	l := install.DetectLaunchers(d, a.tlauncherDir)
	res.Official = len(l.OfficialProfileFiles) > 0
	res.TLauncher = l.TLauncher
	if st, err := install.LoadState(install.NewPaths(d)); err == nil && st.PackVersion > 0 {
		res.Installed = true
		res.PackVersion = st.PackVersion
	}
	return res
}

func (a *App) ChooseDir() (string, error) {
	if !a.op.TryLock() {
		return "", &codeError{code: codeBusy}
	}
	defer a.op.Unlock()
	current := a.dir()
	chosen, err := a.pickDir(current)
	if err != nil {
		a.logOutsideInstall(current, slog.LevelError, "choose dir failed", "error", err.Error())
		return "", &codeError{code: codeUnknown}
	}
	if chosen == "" {
		return "", nil
	}
	a.setDir(chosen)
	return chosen, nil
}

func openLogFile(minecraftDir string) (*os.File, error) {
	if !isDir(minecraftDir) {
		return nil, os.ErrNotExist
	}
	packDir := install.NewPaths(minecraftDir).PackDir
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		return nil, err
	}
	return openAppendLog(filepath.Join(packDir, logFileName))
}

func openAppendLog(path string) (*os.File, error) {
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogSize {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	return os.OpenFile(path, flags, 0o644)
}

func (a *App) openLogOutsideInstall(minecraftDir string) (*os.File, error) {
	packDir := install.NewPaths(minecraftDir).PackDir
	if isDir(minecraftDir) && isDir(packDir) {
		if f, err := openAppendLog(filepath.Join(packDir, logFileName)); err == nil {
			return f, nil
		}
	}
	if a.fallbackLog == "" {
		return nil, os.ErrNotExist
	}
	return openAppendLog(a.fallbackLog)
}

func (a *App) logOutsideInstall(minecraftDir string, level slog.Level, msg string, args ...any) {
	f, err := a.openLogOutsideInstall(minecraftDir)
	if err != nil {
		return
	}
	defer f.Close()
	slog.New(slog.NewTextHandler(f, nil)).Log(context.Background(), level, msg, args...)
}

func (a *App) writeFallback(data []byte) {
	if a.fallbackLog == "" {
		return
	}
	f, err := openAppendLog(a.fallbackLog)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(data)
}

func (a *App) Install() (InstallResult, error) {
	if !a.op.TryLock() {
		return InstallResult{}, &codeError{code: codeBusy}
	}
	defer a.op.Unlock()

	d := a.dir()
	l := install.DetectLaunchers(d, a.tlauncherDir)
	if isDir(d) && len(l.OfficialProfileFiles) == 0 && !l.TLauncher {
		a.logOutsideInstall(d, slog.LevelError, "install refused: no launcher found", "installerVersion", version, "minecraftDir", d)
		return InstallResult{}, &codeError{code: codeNoLauncher}
	}
	var w io.Writer = io.Discard
	if f, err := openLogFile(d); err == nil {
		defer f.Close()
		w = f
	}
	log := slog.New(slog.NewTextHandler(w, nil))
	log.Info("install start", "installerVersion", version, "minecraftDir", d, "official", len(l.OfficialProfileFiles), "tlauncher", l.TLauncher)

	th := newThrottle(a.now, progressGap, a.emit)
	res, err := a.run(a.ctx, install.RunOptions{
		MinecraftDir:     d,
		ManifestURL:      manifestURL,
		FabricMetaURL:    fabricMetaURL,
		InstallerVersion: version,
		TLauncherDir:     a.tlauncherDir,
		Log:              log,
	}, th.progress)
	if err != nil {
		code := errorCode(err)
		log.Error("install failed", "code", code, "error", err.Error())
		return InstallResult{}, &codeError{code: code}
	}

	out := InstallResult{
		PackVersion:       res.PackVersion,
		Official:          len(res.Launchers.OfficialProfileFiles) > 0,
		TLauncher:         res.Launchers.TLauncher,
		InstallerOutdated: res.InstallerOutdated,
		InstallerURL:      res.InstallerURL,
	}
	if out.InstallerURL == "" {
		out.InstallerURL = defaultInstallerURL
	}
	log.Info("install done", "packVersion", out.PackVersion, "installerOutdated", out.InstallerOutdated)
	return out, nil
}

func (a *App) Uninstall() error {
	if !a.op.TryLock() {
		return &codeError{code: codeBusy}
	}
	defer a.op.Unlock()

	d := a.dir()
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	log.Info("uninstall start", "installerVersion", version, "minecraftDir", d)
	err := a.uninstall(install.RunOptions{MinecraftDir: d, TLauncherDir: a.tlauncherDir, Log: log})
	if err == nil {
		return nil
	}
	code := errorCode(err)
	log.Error("uninstall failed", "code", code, "error", err.Error())
	f, ferr := openLogFile(d)
	if ferr != nil {
		log.Error("open installer.log failed", "error", ferr.Error())
		a.writeFallback(buf.Bytes())
		return &codeError{code: code}
	}
	_, werr := f.Write(buf.Bytes())
	cerr := f.Close()
	if werr != nil || cerr != nil {
		log.Error("write installer.log failed", "writeError", fmt.Sprint(werr), "closeError", fmt.Sprint(cerr))
		a.writeFallback(buf.Bytes())
	}
	return &codeError{code: code}
}

func (a *App) OpenLogFolder() error {
	d := a.dir()
	target := install.NewPaths(d).PackDir
	if !isDir(target) {
		target = d
	}
	if !isDir(target) {
		return &codeError{code: install.CodeNoMinecraft}
	}
	if err := a.openFolder(target); err != nil {
		a.logOutsideInstall(d, slog.LevelError, "open log folder failed", "folder", target, "error", err.Error())
		return &codeError{code: codeUnknown}
	}
	return nil
}

func (a *App) Version() string {
	return version
}

func openInExplorer(dir string) error {
	cmd := exec.Command("explorer.exe", dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
