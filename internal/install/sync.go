package install

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
)

const (
	maxParallel = 4
	maxAttempts = 3
	modsPrefix  = "mods/"
	packsPrefix = "resourcepacks/"
	partSuffix  = ".part"
)

var retryBackoff = 500 * time.Millisecond

type Targets struct {
	ModsDir          string
	ResourcePackDirs []string
}

type Progress struct {
	Done    int
	Total   int
	Current string
}

type item struct {
	file   manifest.File
	dest   string
	isMods bool
	sha    string
}

func SyncFiles(ctx context.Context, hc *http.Client, files []manifest.File, t Targets, st *State, progress func(Progress)) error {
	if hc == nil {
		hc = http.DefaultClient
	}
	if st.Files == nil {
		st.Files = map[string]string{}
	}
	items, err := plan(files, t)
	if err != nil {
		return err
	}
	desired := make(map[string]string, len(items))
	for _, it := range items {
		desired[foldPath(it.dest)] = it.dest
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		mu       sync.Mutex
		firstErr error
		done     int
		wg       sync.WaitGroup
	)
	sem := make(chan struct{}, maxParallel)
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		mu.Unlock()
	}
	finish := func(it item, record bool) {
		mu.Lock()
		defer mu.Unlock()
		if record {
			st.Files[it.dest] = it.sha
		}
		done++
		if progress != nil {
			progress(Progress{Done: done, Total: len(items), Current: filepath.Base(it.dest)})
		}
	}

	for _, it := range items {
		sem <- struct{}{}
		if runCtx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func(it item) {
			defer wg.Done()
			defer func() { <-sem }()
			mu.Lock()
			_, tracked := st.Files[it.dest]
			mu.Unlock()
			record, err := installOne(runCtx, hc, it, tracked)
			if err != nil {
				fail(err)
				return
			}
			finish(it, record)
		}(it)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return err
	}
	if firstErr != nil {
		return firstErr
	}
	return removeStale(t, st, desired)
}

func plan(files []manifest.File, t Targets) ([]item, error) {
	var items []item
	seen := map[string]bool{}
	for _, f := range files {
		if f.Side == manifest.SideServer {
			continue
		}
		var prefix string
		var dirs []string
		var isMods bool
		switch {
		case strings.HasPrefix(f.Path, modsPrefix):
			prefix, dirs, isMods = modsPrefix, []string{t.ModsDir}, true
		case strings.HasPrefix(f.Path, packsPrefix):
			prefix, dirs = packsPrefix, t.ResourcePackDirs
		default:
			return nil, invalidPath(f.Path)
		}
		name := strings.TrimPrefix(f.Path, prefix)
		if !plainName(name) {
			return nil, invalidPath(f.Path)
		}
		for _, d := range dirs {
			dest := filepath.Join(d, name)
			if seen[foldPath(dest)] {
				return nil, &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("duplicate destination %q", f.Path)}
			}
			seen[foldPath(dest)] = true
			items = append(items, item{file: f, dest: dest, isMods: isMods, sha: strings.ToLower(f.SHA512)})
		}
	}
	return items, nil
}

func invalidPath(p string) error {
	return &UserError{Code: CodeManifestInvalid, Err: fmt.Errorf("invalid path %q", p)}
}

func plainName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "/\\:")
}

func installOne(ctx context.Context, hc *http.Client, it item, tracked bool) (bool, error) {
	existing, err := hashFile(it.dest)
	switch {
	case err == nil && existing == it.sha:
		return true, nil
	case err == nil && !it.isMods && !tracked:
		return false, nil
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return false, fsError(err)
	}
	if err := os.MkdirAll(filepath.Dir(it.dest), 0o755); err != nil {
		return false, fsError(err)
	}
	part := it.dest + partSuffix
	defer os.Remove(part)
	if err := downloadWithRetry(ctx, hc, it, part); err != nil {
		return false, err
	}
	if err := os.Rename(part, it.dest); err != nil {
		return false, fsError(err)
	}
	return true, nil
}

func downloadWithRetry(ctx context.Context, hc *http.Client, it item, part string) error {
	var last error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err := downloadOnce(ctx, hc, it, part)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ue *UserError
		if !errors.As(err, &ue) || ue.Code != CodeNoNetwork || !isRetryable(ue.Err) {
			return err
		}
		last = err
		if attempt < maxAttempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryBackoff * time.Duration(attempt)):
			}
		}
	}
	return last
}

type httpStatusError struct{ status int }

func (e *httpStatusError) Error() string { return fmt.Sprintf("http status %d", e.status) }

func isRetryable(err error) bool {
	var se *httpStatusError
	if errors.As(err, &se) {
		return se.status >= 500
	}
	return true
}

func downloadOnce(ctx context.Context, hc *http.Client, it item, part string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, it.file.URL, nil)
	if err != nil {
		return &UserError{Code: CodeManifestInvalid, Err: err}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return &UserError{Code: CodeNoNetwork, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &UserError{Code: CodeNoNetwork, Err: &httpStatusError{status: resp.StatusCode}}
	}
	out, err := os.Create(part)
	if err != nil {
		return fsError(err)
	}
	h := sha512.New()
	w := &recordWriter{w: io.MultiWriter(out, h)}
	_, copyErr := io.Copy(w, resp.Body)
	closeErr := out.Close()
	if w.err != nil {
		return fsError(w.err)
	}
	if copyErr != nil {
		return &UserError{Code: CodeNoNetwork, Err: copyErr}
	}
	if closeErr != nil {
		return fsError(closeErr)
	}
	if hex.EncodeToString(h.Sum(nil)) != it.sha {
		return &UserError{Code: CodeHashMismatch, Err: fmt.Errorf("%s", it.file.Path)}
	}
	return nil
}

type recordWriter struct {
	w   io.Writer
	err error
}

func (r *recordWriter) Write(p []byte) (int, error) {
	n, err := r.w.Write(p)
	if err != nil {
		r.err = err
	}
	return n, err
}

func fsError(err error) error {
	if code := classifyFS(err); code != "" {
		return &UserError{Code: code, Err: err}
	}
	return err
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha512.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func removeStale(t Targets, st *State, desired map[string]string) error {
	allowed := append([]string{t.ModsDir}, t.ResourcePackDirs...)
	var firstErr error
	for dest := range st.Files {
		if exact, ok := desired[foldPath(dest)]; ok {
			if exact != dest {
				delete(st.Files, dest)
			}
			continue
		}
		if !insideAny(allowed, dest) {
			delete(st.Files, dest)
			continue
		}
		if !insideAny([]string{t.ModsDir}, dest) {
			sum, err := hashFile(dest)
			if errors.Is(err, os.ErrNotExist) || (err == nil && sum != st.Files[dest]) {
				delete(st.Files, dest)
				continue
			}
			if err != nil {
				if firstErr == nil {
					firstErr = fsError(err)
				}
				continue
			}
		}
		err := os.Remove(dest)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			if firstErr == nil {
				firstErr = fsError(err)
			}
			continue
		}
		delete(st.Files, dest)
	}
	return firstErr
}

func insideAny(dirs []string, path string) bool {
	parent := foldPath(filepath.Dir(filepath.Clean(path)))
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if parent == foldPath(filepath.Clean(d)) {
			return true
		}
	}
	return false
}
