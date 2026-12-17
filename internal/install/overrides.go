package install

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"path"
	"path/filepath"
	"strings"
)

const maxOverridesSize = 64 << 20

type overrideFile struct {
	rel  string
	data []byte
}

func invalidOverrides(msg string) error {
	return &UserError{Code: CodeManifestInvalid, Err: errors.New(msg)}
}

func safeOverrideName(name string) (string, bool, error) {
	if name == "" || strings.ContainsAny(name, "\\:") || strings.HasPrefix(name, "/") {
		return "", false, invalidOverrides("unsafe path in overrides: " + name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", false, invalidOverrides("unsafe path in overrides: " + name)
		}
	}
	clean := path.Clean(name)
	if !strings.HasPrefix(clean, "config/") {
		return "", false, nil
	}
	return clean, true, nil
}

func ApplyOverrides(zipData []byte, gameDirs []string) error {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return &UserError{Code: CodeManifestInvalid, Err: err}
	}
	var files []overrideFile
	var total int64
	for _, f := range zr.File {
		rel, keep, err := safeOverrideName(f.Name)
		if err != nil {
			return err
		}
		if !keep || f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		total += int64(f.UncompressedSize64)
		if f.UncompressedSize64 > maxOverridesSize || total > maxOverridesSize {
			return invalidOverrides("overrides too large")
		}
		rc, err := f.Open()
		if err != nil {
			return &UserError{Code: CodeManifestInvalid, Err: err}
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxOverridesSize+1))
		rc.Close()
		if err != nil {
			return &UserError{Code: CodeManifestInvalid, Err: err}
		}
		if int64(len(data)) > int64(f.UncompressedSize64) {
			return invalidOverrides("overrides entry larger than declared")
		}
		files = append(files, overrideFile{rel: rel, data: data})
	}
	for _, dir := range gameDirs {
		for _, f := range files {
			if err := writeFileAtomic(filepath.Join(dir, filepath.FromSlash(f.rel)), f.data); err != nil {
				return err
			}
		}
	}
	return nil
}
