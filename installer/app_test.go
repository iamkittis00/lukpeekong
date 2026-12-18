package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iamkittis00/lukpeekong/internal/install"
)

func newTestApp(t *testing.T, dir string) *App {
	t.Helper()
	a := NewApp()
	a.ctx = context.Background()
	a.minecraftDir = dir
	a.tlauncherDir = filepath.Join(t.TempDir(), "no-tlauncher")
	a.emit = func(ProgressEvent) {}
	a.pickDir = func(string) (string, error) { return "", nil }
	a.openFolder = func(string) error { return nil }
	a.fallbackLog = filepath.Join(t.TempDir(), fallbackLogName)
	return a
}

func withOfficialLauncher(t *testing.T, dir string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "launcher_profiles.json"), []byte(`{"profiles":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newInstallableApp(t *testing.T) *App {
	t.Helper()
	return newTestApp(t, withOfficialLauncher(t, t.TempDir()))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func codeOf(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	raw, ok := formatError(err).(string)
	if !ok {
		t.Fatalf("formatError returned %T, want string", formatError(err))
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("formatError output %q is not json: %v", raw, err)
	}
	return body.Code
}

func readLog(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(install.NewPaths(dir).PackDir, logFileName))
	if err != nil {
		t.Fatalf("read installer.log: %v", err)
	}
	return string(data)
}

func TestFormatErrorUsesUserErrorCode(t *testing.T) {
	err := &install.UserError{Code: install.CodeFileLocked, Err: errors.New("in use")}
	if got := codeOf(t, err); got != install.CodeFileLocked {
		t.Fatalf("code = %q, want %q", got, install.CodeFileLocked)
	}
}

func TestFormatErrorWrappedUserError(t *testing.T) {
	err := errors.Join(errors.New("outer"), &install.UserError{Code: install.CodeDiskFull})
	if got := codeOf(t, err); got != install.CodeDiskFull {
		t.Fatalf("code = %q, want %q", got, install.CodeDiskFull)
	}
}

func TestFormatErrorUnknownForPlainError(t *testing.T) {
	if got := codeOf(t, errors.New("boom")); got != codeUnknown {
		t.Fatalf("code = %q, want %q", got, codeUnknown)
	}
}

func TestThrottleDropsBurstButKeepsFinal(t *testing.T) {
	clock := time.Unix(1000, 0)
	var got []ProgressEvent
	th := newThrottle(func() time.Time { return clock }, 100*time.Millisecond, func(e ProgressEvent) { got = append(got, e) })
	for i := 1; i <= 5; i++ {
		th.progress(install.Progress{Done: i, Total: 5, Current: "mod.jar"})
	}
	if len(got) != 2 {
		t.Fatalf("emitted %d events, want 2 (first and final): %+v", len(got), got)
	}
	if got[0].Done != 1 || got[1].Done != 5 || got[1].Total != 5 {
		t.Fatalf("unexpected events %+v", got)
	}
}

func TestThrottleEmitsAgainAfterGap(t *testing.T) {
	clock := time.Unix(1000, 0)
	var got []ProgressEvent
	th := newThrottle(func() time.Time { return clock }, 100*time.Millisecond, func(e ProgressEvent) { got = append(got, e) })
	th.progress(install.Progress{Done: 1, Total: 10, Current: "a.jar"})
	clock = clock.Add(50 * time.Millisecond)
	th.progress(install.Progress{Done: 2, Total: 10, Current: "b.jar"})
	clock = clock.Add(60 * time.Millisecond)
	th.progress(install.Progress{Done: 3, Total: 10, Current: "c.jar"})
	if len(got) != 2 || got[1].Current != "c.jar" {
		t.Fatalf("events = %+v, want a.jar then c.jar", got)
	}
}

func TestDetectMissingDirReturnsEmptyDir(t *testing.T) {
	a := newTestApp(t, filepath.Join(t.TempDir(), "missing", ".minecraft"))
	res := a.Detect()
	if res.MinecraftDir != "" || res.Official || res.Installed {
		t.Fatalf("Detect() = %+v, want empty result", res)
	}
}

func TestDetectInstalledPack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "สมชาย ใจดี", ".minecraft")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "launcher_profiles.json"), []byte(`{"profiles":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := install.SaveState(install.NewPaths(dir), install.State{PackVersion: 3, Files: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	res := a.Detect()
	want := DetectResult{MinecraftDir: dir, Official: true, TLauncher: false, Installed: true, PackVersion: 3}
	if res != want {
		t.Fatalf("Detect() = %+v, want %+v", res, want)
	}
}

func TestDetectUnreadableStateIsNotInstalled(t *testing.T) {
	dir := t.TempDir()
	p := install.NewPaths(dir)
	if err := os.MkdirAll(p.PackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.PackDir, ".installed.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	if res := a.Detect(); res.Installed || res.PackVersion != 0 || res.MinecraftDir != dir {
		t.Fatalf("Detect() = %+v, want not installed", res)
	}
}

func TestDetectTLauncherDir(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	a.tlauncherDir = t.TempDir()
	if res := a.Detect(); !res.TLauncher {
		t.Fatalf("Detect() = %+v, want tlauncher true", res)
	}
}

func TestInstallPassesOptionsAndReturnsResult(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, withOfficialLauncher(t, dir))
	var got install.RunOptions
	a.run = func(_ context.Context, o install.RunOptions, progress func(install.Progress)) (install.Result, error) {
		got = o
		progress(install.Progress{Done: 1, Total: 1, Current: "x.jar"})
		return install.Result{PackVersion: 4, Launchers: install.Launchers{TLauncher: true}}, nil
	}
	var events []ProgressEvent
	a.emit = func(e ProgressEvent) { events = append(events, e) }
	res, err := a.Install()
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if got.MinecraftDir != dir || got.ManifestURL != manifestURL || got.FabricMetaURL != fabricMetaURL || got.TLauncherDir != a.tlauncherDir || got.InstallerVersion != version || got.Log == nil {
		t.Fatalf("RunOptions = %+v", got)
	}
	if res.PackVersion != 4 || !res.TLauncher || res.Official || res.InstallerOutdated {
		t.Fatalf("Install() = %+v", res)
	}
	if len(events) != 1 || events[0].Current != "x.jar" {
		t.Fatalf("events = %+v", events)
	}
	log := readLog(t, dir)
	for _, want := range []string{"install start", "minecraftDir=", "install done"} {
		if !strings.Contains(log, want) {
			t.Fatalf("installer.log missing %q:\n%s", want, log)
		}
	}
}

func TestInstallOutdatedFallsBackToReleaseURL(t *testing.T) {
	a := newInstallableApp(t)
	a.run = func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error) {
		return install.Result{PackVersion: 2, InstallerOutdated: true}, nil
	}
	res, err := a.Install()
	if err != nil {
		t.Fatal(err)
	}
	if !res.InstallerOutdated || res.InstallerURL != defaultInstallerURL {
		t.Fatalf("Install() = %+v", res)
	}
}

func TestInstallUserErrorReturnsCodeAndLogs(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, withOfficialLauncher(t, dir))
	a.run = func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error) {
		return install.Result{}, &install.UserError{Code: install.CodeNoNetwork, Err: errors.New("dial tcp: timeout")}
	}
	_, err := a.Install()
	if got := codeOf(t, err); got != install.CodeNoNetwork {
		t.Fatalf("code = %q", got)
	}
	log := readLog(t, dir)
	if !strings.Contains(log, "install failed") || !strings.Contains(log, "dial tcp: timeout") {
		t.Fatalf("installer.log missing failure details:\n%s", log)
	}
}

func TestInstallPlainErrorBecomesUnknown(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, withOfficialLauncher(t, dir))
	a.run = func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error) {
		return install.Result{}, errors.New("launcher profiles file is not a valid json object")
	}
	_, err := a.Install()
	if got := codeOf(t, err); got != codeUnknown {
		t.Fatalf("code = %q", got)
	}
	if !strings.Contains(readLog(t, dir), "not a valid json object") {
		t.Fatal("full error not written to installer.log")
	}
}

func TestInstallMissingDirDoesNotCreateIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".minecraft")
	a := newTestApp(t, dir)
	_, err := a.Install()
	if got := codeOf(t, err); got != install.CodeNoMinecraft {
		t.Fatalf("code = %q, want no-minecraft", got)
	}
	if _, statErr := os.Stat(dir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Install created %s (stat err %v)", dir, statErr)
	}
}

func TestInstallSecondCallWhileRunningIsBusy(t *testing.T) {
	a := newInstallableApp(t)
	started := make(chan struct{})
	release := make(chan struct{})
	a.run = func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error) {
		close(started)
		<-release
		return install.Result{PackVersion: 1}, nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.Install()
		done <- err
	}()
	<-started
	_, err := a.Install()
	if got := codeOf(t, err); got != codeBusy {
		t.Fatalf("second Install code = %q, want busy", got)
	}
	if got := codeOf(t, a.Uninstall()); got != codeBusy {
		t.Fatalf("Uninstall during install code = %q, want busy", got)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first Install error = %v", err)
	}
}

func TestLogIsTruncatedWhenTooLarge(t *testing.T) {
	dir := t.TempDir()
	p := install.NewPaths(dir)
	if err := os.MkdirAll(p.PackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", maxLogSize+1)
	if err := os.WriteFile(filepath.Join(p.PackDir, logFileName), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, withOfficialLauncher(t, dir))
	a.run = func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error) {
		return install.Result{PackVersion: 1}, nil
	}
	if _, err := a.Install(); err != nil {
		t.Fatal(err)
	}
	if log := readLog(t, dir); len(log) > maxLogSize || !strings.Contains(log, "install start") {
		t.Fatalf("log size %d, want truncated and fresh", len(log))
	}
}

func TestUninstallFailureWritesLogAndCode(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	a.uninstall = func(o install.RunOptions) error {
		o.Log.Info("removing pack dir")
		return &install.UserError{Code: install.CodeLauncherRunning, Err: errors.New("launcher open")}
	}
	if got := codeOf(t, a.Uninstall()); got != install.CodeLauncherRunning {
		t.Fatalf("code = %q", got)
	}
	log := readLog(t, dir)
	for _, want := range []string{"uninstall start", "removing pack dir", "uninstall failed", "launcher open"} {
		if !strings.Contains(log, want) {
			t.Fatalf("installer.log missing %q:\n%s", want, log)
		}
	}
}

func TestUninstallSuccessLeavesNoPackDir(t *testing.T) {
	dir := t.TempDir()
	if err := install.SaveState(install.NewPaths(dir), install.State{PackVersion: 1, Files: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	a.uninstall = install.Uninstall
	if err := a.Uninstall(); err != nil {
		t.Fatalf("Uninstall() = %v", err)
	}
	if _, err := os.Stat(install.NewPaths(dir).PackDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pack dir still exists after uninstall (stat err %v)", err)
	}
}

func TestChooseDirCancelKeepsCurrentDir(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	got, err := a.ChooseDir()
	if err != nil || got != "" {
		t.Fatalf("ChooseDir() = %q, %v", got, err)
	}
	if a.Detect().MinecraftDir != dir {
		t.Fatal("cancel changed the minecraft dir")
	}
}

func TestChooseDirSetsDirUsedByInstall(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	chosen := withOfficialLauncher(t, t.TempDir())
	var opened string
	a.pickDir = func(def string) (string, error) {
		opened = def
		return chosen, nil
	}
	got, err := a.ChooseDir()
	if err != nil || got != chosen {
		t.Fatalf("ChooseDir() = %q, %v", got, err)
	}
	if opened == "" {
		t.Fatal("picker was not given a starting folder")
	}
	var used string
	a.run = func(_ context.Context, o install.RunOptions, _ func(install.Progress)) (install.Result, error) {
		used = o.MinecraftDir
		return install.Result{}, nil
	}
	if _, err := a.Install(); err != nil {
		t.Fatal(err)
	}
	if used != chosen {
		t.Fatalf("Install used %q, want %q", used, chosen)
	}
}

func TestOpenLogFolderPrefersPackDir(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	var opened string
	a.openFolder = func(d string) error {
		opened = d
		return nil
	}
	if err := a.OpenLogFolder(); err != nil || opened != dir {
		t.Fatalf("OpenLogFolder() opened %q err %v, want minecraft dir", opened, err)
	}
	if err := os.MkdirAll(install.NewPaths(dir).PackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.OpenLogFolder(); err != nil || opened != install.NewPaths(dir).PackDir {
		t.Fatalf("OpenLogFolder() opened %q err %v, want pack dir", opened, err)
	}
}

func TestOpenLogFolderMissingDir(t *testing.T) {
	a := newTestApp(t, filepath.Join(t.TempDir(), "nope"))
	if got := codeOf(t, a.OpenLogFolder()); got != install.CodeNoMinecraft {
		t.Fatalf("code = %q", got)
	}
}

func TestInstallWithoutLauncherIsRefusedBeforeRun(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, dir)
	called := false
	a.run = func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error) {
		called = true
		return install.Result{}, nil
	}
	_, err := a.Install()
	if got := codeOf(t, err); got != codeNoLauncher {
		t.Fatalf("code = %q, want %q", got, codeNoLauncher)
	}
	if called {
		t.Fatal("install.Run was called although no launcher was found")
	}
	if _, statErr := os.Stat(install.NewPaths(dir).PackDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("pack dir created in a folder without a launcher (stat err %v)", statErr)
	}
	if log := readFile(t, a.fallbackLog); !strings.Contains(log, "no launcher found") {
		t.Fatalf("refusal not logged:\n%s", log)
	}
}

func TestInstallTLauncherOnlyIsAllowed(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.tlauncherDir = t.TempDir()
	called := false
	a.run = func(context.Context, install.RunOptions, func(install.Progress)) (install.Result, error) {
		called = true
		return install.Result{PackVersion: 1, Launchers: install.Launchers{TLauncher: true}}, nil
	}
	if _, err := a.Install(); err != nil || !called {
		t.Fatalf("Install() err = %v, run called = %v", err, called)
	}
}

func TestUninstallLogFallsBackWhenPackLogUnavailable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "gone", ".minecraft")
	a := newTestApp(t, dir)
	a.uninstall = func(install.RunOptions) error {
		return errors.New("remove failed: access denied")
	}
	if got := codeOf(t, a.Uninstall()); got != codeUnknown {
		t.Fatalf("code = %q", got)
	}
	log := readFile(t, a.fallbackLog)
	for _, want := range []string{"uninstall failed", "access denied", "open installer.log failed"} {
		if !strings.Contains(log, want) {
			t.Fatalf("fallback log missing %q:\n%s", want, log)
		}
	}
}

func TestChooseDirErrorIsLogged(t *testing.T) {
	a := newTestApp(t, t.TempDir())
	a.pickDir = func(string) (string, error) { return "", errors.New("dialog exploded") }
	if _, err := a.ChooseDir(); codeOf(t, err) != codeUnknown {
		t.Fatalf("ChooseDir() err = %v", err)
	}
	if log := readFile(t, a.fallbackLog); !strings.Contains(log, "choose dir failed") || !strings.Contains(log, "dialog exploded") {
		t.Fatalf("dialog error not logged:\n%s", log)
	}
}

func TestOpenLogFolderErrorIsLoggedInPackLog(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(install.NewPaths(dir).PackDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, dir)
	a.openFolder = func(string) error { return errors.New("explorer missing") }
	if got := codeOf(t, a.OpenLogFolder()); got != codeUnknown {
		t.Fatalf("code = %q", got)
	}
	if log := readLog(t, dir); !strings.Contains(log, "open log folder failed") || !strings.Contains(log, "explorer missing") {
		t.Fatalf("explorer error not logged:\n%s", log)
	}
}
