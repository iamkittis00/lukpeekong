package pack

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
	"github.com/iamkittis00/lukpeekong/internal/modrinth"
)

type Lookup interface {
	LatestVersion(ctx context.Context, slug, mc string, loaders []string) (*modrinth.Version, error)
	ProjectSlug(ctx context.Context, projectID string) (string, error)
}

type versionProjectLookup interface {
	VersionProject(ctx context.Context, versionID string) (string, error)
}

type SourceEntry struct {
	Slug string        `json:"slug"`
	Side manifest.Side `json:"side"`
}

type Source struct {
	PackVersion   int             `json:"packVersion"`
	Minecraft     string          `json:"minecraft"`
	FabricLoader  string          `json:"fabricLoader"`
	Server        manifest.Server `json:"server"`
	Mods          []SourceEntry   `json:"mods"`
	ResourcePacks []SourceEntry   `json:"resourcePacks"`
}

type resolved struct {
	file    manifest.File
	version *modrinth.Version
	loaders []string
	dir     string
}

type resolver struct {
	l       Lookup
	mc      string
	items   map[string]*resolved
	missing []string
	slugs   map[string]string
}

func mergeSide(a, b manifest.Side) manifest.Side {
	if a == b {
		return a
	}
	return manifest.SideBoth
}

func primaryFile(v *modrinth.Version) (modrinth.VersionFile, bool) {
	for _, f := range v.Files {
		if f.Primary {
			return f, true
		}
	}
	if len(v.Files) > 0 {
		return v.Files[0], true
	}
	return modrinth.VersionFile{}, false
}

func (r *resolver) visit(ctx context.Context, slug string, side manifest.Side, loaders []string, dir string) error {
	if it, ok := r.items[slug]; ok {
		merged := mergeSide(it.file.Side, side)
		if merged == it.file.Side {
			return nil
		}
		it.file.Side = merged
		return r.visitDeps(ctx, it)
	}
	v, err := r.l.LatestVersion(ctx, slug, r.mc, loaders)
	if err != nil {
		if errors.Is(err, modrinth.ErrNotFound) {
			r.missing = append(r.missing, slug)
			return nil
		}
		return fmt.Errorf("%s: %w", slug, err)
	}
	pf, ok := primaryFile(v)
	if !ok {
		r.missing = append(r.missing, slug)
		return nil
	}
	it := &resolved{
		file: manifest.File{
			Slug:   slug,
			Path:   dir + "/" + pf.Filename,
			URL:    pf.URL,
			SHA512: pf.SHA512,
			Side:   side,
			Size:   pf.Size,
		},
		version: v,
		loaders: loaders,
		dir:     dir,
	}
	r.items[slug] = it
	return r.visitDeps(ctx, it)
}

func (r *resolver) depSlug(ctx context.Context, d modrinth.Dependency) (string, error) {
	projectID := d.ProjectID
	if projectID == "" {
		vl, ok := r.l.(versionProjectLookup)
		if !ok || d.VersionID == "" {
			return "", nil
		}
		id, err := vl.VersionProject(ctx, d.VersionID)
		if err != nil {
			return "", err
		}
		projectID = id
	}
	if s, ok := r.slugs[projectID]; ok {
		return s, nil
	}
	s, err := r.l.ProjectSlug(ctx, projectID)
	if err != nil {
		return "", err
	}
	r.slugs[projectID] = s
	return s, nil
}

func (r *resolver) visitDeps(ctx context.Context, it *resolved) error {
	for _, d := range it.version.Dependencies {
		if d.DependencyType != "required" {
			continue
		}
		s, err := r.depSlug(ctx, d)
		if err != nil {
			return fmt.Errorf("dependency ของ %s: %w", it.file.Slug, err)
		}
		if s == "" {
			continue
		}
		if err := r.visit(ctx, s, it.file.Side, it.loaders, it.dir); err != nil {
			return err
		}
	}
	return nil
}

func Resolve(ctx context.Context, l Lookup, src Source) ([]manifest.File, error) {
	r := &resolver{l: l, mc: src.Minecraft, items: map[string]*resolved{}, slugs: map[string]string{}}
	for _, e := range src.Mods {
		if err := r.visit(ctx, e.Slug, e.Side, []string{"fabric"}, "mods"); err != nil {
			return nil, err
		}
	}
	for _, e := range src.ResourcePacks {
		if err := r.visit(ctx, e.Slug, e.Side, []string{"minecraft"}, "resourcepacks"); err != nil {
			return nil, err
		}
	}
	if len(r.missing) > 0 {
		sort.Strings(r.missing)
		return nil, fmt.Errorf("ไม่พบสำหรับ Minecraft %s: %s", src.Minecraft, strings.Join(dedupe(r.missing), ", "))
	}
	files := make([]manifest.File, 0, len(r.items))
	for _, it := range r.items {
		files = append(files, it.file)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Slug < files[j].Slug })
	return files, nil
}

func dedupe(sorted []string) []string {
	var out []string
	for i, s := range sorted {
		if i == 0 || s != sorted[i-1] {
			out = append(out, s)
		}
	}
	return out
}
