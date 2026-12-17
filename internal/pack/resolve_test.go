package pack_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/iamkittis00/lukpeekong/internal/manifest"
	"github.com/iamkittis00/lukpeekong/internal/modrinth"
	"github.com/iamkittis00/lukpeekong/internal/pack"
)

type fakeLookup struct {
	versions map[string]*modrinth.Version
	slugs    map[string]string
	loaders  map[string][]string
}

func (f *fakeLookup) LatestVersion(ctx context.Context, slug, mc string, loaders []string) (*modrinth.Version, error) {
	if f.loaders != nil {
		f.loaders[slug] = loaders
	}
	v, ok := f.versions[slug]
	if !ok {
		return nil, fmt.Errorf("%w: %s", modrinth.ErrNotFound, slug)
	}
	return v, nil
}

func (f *fakeLookup) ProjectSlug(ctx context.Context, id string) (string, error) {
	s, ok := f.slugs[id]
	if !ok {
		return "", modrinth.ErrNotFound
	}
	return s, nil
}

func ver(project, file string, deps ...modrinth.Dependency) *modrinth.Version {
	return &modrinth.Version{
		ID:        "v-" + project,
		ProjectID: project,
		Files: []modrinth.VersionFile{
			{URL: "https://cdn/x-" + file, Filename: "x-" + file, SHA512: "x", Size: 1},
			{URL: "https://cdn/" + file, Filename: file, Primary: true, SHA512: "h-" + project, Size: 7},
		},
		Dependencies: deps,
	}
}

func req(id string) modrinth.Dependency {
	return modrinth.Dependency{ProjectID: id, DependencyType: "required"}
}

func bySlug(files []manifest.File) map[string]manifest.File {
	m := map[string]manifest.File{}
	for _, f := range files {
		m[f.Slug] = f
	}
	return m
}

func TestResolveAddsRequiredDeps(t *testing.T) {
	l := &fakeLookup{
		versions: map[string]*modrinth.Version{
			"farm": ver("pf", "farm.jar", req("pa"), modrinth.Dependency{ProjectID: "po", DependencyType: "optional"}),
			"arch": ver("pa", "arch.jar"),
			"opt":  ver("po", "opt.jar"),
		},
		slugs: map[string]string{"pa": "arch", "po": "opt"},
	}
	files, err := pack.Resolve(context.Background(), l, pack.Source{
		Minecraft: "1.21.1",
		Mods:      []pack.SourceEntry{{Slug: "farm", Side: manifest.SideBoth}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := bySlug(files)
	if len(files) != 2 || m["farm"].Slug == "" || m["arch"].Slug == "" {
		t.Fatalf("files = %+v", files)
	}
	if files[0].Slug != "arch" || files[1].Slug != "farm" {
		t.Errorf("order = %v, %v", files[0].Slug, files[1].Slug)
	}
	f := m["farm"]
	if f.Path != "mods/farm.jar" || f.URL != "https://cdn/farm.jar" || f.SHA512 != "h-pf" || f.Size != 7 {
		t.Errorf("farm = %+v", f)
	}
}

func TestResolveMergesSide(t *testing.T) {
	l := &fakeLookup{
		versions: map[string]*modrinth.Version{
			"cm":   ver("pc", "cm.jar", req("pa")),
			"sm":   ver("ps", "sm.jar", req("pa")),
			"arch": ver("pa", "arch.jar"),
		},
		slugs: map[string]string{"pa": "arch"},
	}
	files, err := pack.Resolve(context.Background(), l, pack.Source{
		Minecraft: "1.21.1",
		Mods: []pack.SourceEntry{
			{Slug: "cm", Side: manifest.SideClient},
			{Slug: "sm", Side: manifest.SideServer},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := bySlug(files)
	if m["arch"].Side != manifest.SideBoth {
		t.Errorf("arch side = %v", m["arch"].Side)
	}
	if m["cm"].Side != manifest.SideClient || m["sm"].Side != manifest.SideServer {
		t.Errorf("sides = %v %v", m["cm"].Side, m["sm"].Side)
	}
}

func TestResolveWidensSideOfAlreadyResolvedSubtree(t *testing.T) {
	l := &fakeLookup{
		versions: map[string]*modrinth.Version{
			"a": ver("pa", "a.jar", req("pb")),
			"b": ver("pb", "b.jar", req("pc")),
			"c": ver("pc", "c.jar"),
		},
		slugs: map[string]string{"pb": "b", "pc": "c"},
	}
	files, err := pack.Resolve(context.Background(), l, pack.Source{
		Minecraft: "1.21.1",
		Mods: []pack.SourceEntry{
			{Slug: "a", Side: manifest.SideClient},
			{Slug: "b", Side: manifest.SideServer},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if bySlug(files)["c"].Side != manifest.SideBoth {
		t.Errorf("c side = %v", bySlug(files)["c"].Side)
	}
}

func TestResolveDedup(t *testing.T) {
	l := &fakeLookup{
		versions: map[string]*modrinth.Version{
			"farm": ver("pf", "farm.jar", req("pa")),
			"arch": ver("pa", "arch.jar"),
		},
		slugs: map[string]string{"pa": "arch"},
	}
	files, err := pack.Resolve(context.Background(), l, pack.Source{
		Minecraft: "1.21.1",
		Mods: []pack.SourceEntry{
			{Slug: "arch", Side: manifest.SideBoth},
			{Slug: "farm", Side: manifest.SideBoth},
			{Slug: "arch", Side: manifest.SideBoth},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
}

func TestResolveTerminatesOnCycle(t *testing.T) {
	l := &fakeLookup{
		versions: map[string]*modrinth.Version{
			"a": ver("pa", "a.jar", req("pb")),
			"b": ver("pb", "b.jar", req("pa")),
		},
		slugs: map[string]string{"pa": "a", "pb": "b"},
	}
	files, err := pack.Resolve(context.Background(), l, pack.Source{
		Minecraft: "1.21.1",
		Mods:      []pack.SourceEntry{{Slug: "a", Side: manifest.SideBoth}},
	})
	if err != nil || len(files) != 2 {
		t.Fatalf("files = %+v err = %v", files, err)
	}
}

func TestResolveReportsAllMissing(t *testing.T) {
	l := &fakeLookup{versions: map[string]*modrinth.Version{"ok": ver("po", "ok.jar")}}
	_, err := pack.Resolve(context.Background(), l, pack.Source{
		Minecraft: "1.21.1",
		Mods: []pack.SourceEntry{
			{Slug: "ok", Side: manifest.SideBoth},
			{Slug: "ghost1", Side: manifest.SideBoth},
			{Slug: "ghost2", Side: manifest.SideBoth},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "ghost1") || !strings.Contains(err.Error(), "ghost2") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveResourcePackPath(t *testing.T) {
	l := &fakeLookup{
		versions: map[string]*modrinth.Version{
			"rp":  ver("prp", "rp.zip"),
			"mod": ver("pm", "mod.jar"),
		},
		loaders: map[string][]string{},
	}
	files, err := pack.Resolve(context.Background(), l, pack.Source{
		Minecraft:     "1.21.1",
		Mods:          []pack.SourceEntry{{Slug: "mod", Side: manifest.SideBoth}},
		ResourcePacks: []pack.SourceEntry{{Slug: "rp", Side: manifest.SideClient}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := bySlug(files)
	if m["rp"].Path != "resourcepacks/rp.zip" || m["mod"].Path != "mods/mod.jar" {
		t.Errorf("paths = %q %q", m["rp"].Path, m["mod"].Path)
	}
	if strings.Join(l.loaders["rp"], ",") != "minecraft" || strings.Join(l.loaders["mod"], ",") != "fabric" {
		t.Errorf("loaders = %v", l.loaders)
	}
}
