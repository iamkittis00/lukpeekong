package modrinth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iamkittis00/lukpeekong/internal/modrinth"
)

func TestLatestVersionQuery(t *testing.T) {
	var gotQuery, gotUA, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("game_versions") + "|" + r.URL.Query().Get("loaders")
		gotUA = r.Header.Get("User-Agent")
		gotPath = r.URL.Path
		w.Write([]byte(`[{"id":"v1","project_id":"p1","version_number":"1.0","files":[
			{"url":"https://cdn/a.jar","filename":"a.jar","primary":false,"size":1,"hashes":{"sha512":"aa"}},
			{"url":"https://cdn/b.jar","filename":"b.jar","primary":true,"size":2,"hashes":{"sha512":"bb"}}],
			"dependencies":[{"project_id":"p2","dependency_type":"required"}]},
			{"id":"v0","project_id":"p1","version_number":"0.9","files":[]}]`))
	}))
	defer srv.Close()
	c := modrinth.New()
	c.BaseURL = srv.URL
	v, err := c.LatestVersion(context.Background(), "farm", "1.21.1", []string{"fabric"})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/project/farm/version" {
		t.Errorf("path = %q", gotPath)
	}
	if gotQuery != `["1.21.1"]|["fabric"]` {
		t.Errorf("query = %q", gotQuery)
	}
	if gotUA != "lukpeekong-pack/1.0" {
		t.Errorf("ua = %q", gotUA)
	}
	if v.ID != "v1" || len(v.Files) != 2 || !v.Files[1].Primary || v.Files[1].SHA512 != "bb" || v.Files[1].Size != 2 {
		t.Errorf("version = %+v", v)
	}
	if len(v.Dependencies) != 1 || v.Dependencies[0].ProjectID != "p2" || v.Dependencies[0].DependencyType != "required" {
		t.Errorf("deps = %+v", v.Dependencies)
	}
}

func TestLatestVersionNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	c := modrinth.New()
	c.BaseURL = srv.URL
	_, err := c.LatestVersion(context.Background(), "x", "1.21.1", []string{"fabric"})
	if !errors.Is(err, modrinth.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestLatestVersion404IsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := modrinth.New()
	c.BaseURL = srv.URL
	_, err := c.LatestVersion(context.Background(), "x", "1.21.1", []string{"fabric"})
	if !errors.Is(err, modrinth.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestProjectSlug(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/project/p2" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Write([]byte(`{"slug":"arch"}`))
	}))
	defer srv.Close()
	c := modrinth.New()
	c.BaseURL = srv.URL
	s, err := c.ProjectSlug(context.Background(), "p2")
	if err != nil || s != "arch" {
		t.Fatalf("slug = %q err = %v", s, err)
	}
}

func TestVersionProject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version/v9" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Write([]byte(`{"id":"v9","project_id":"p9"}`))
	}))
	defer srv.Close()
	c := modrinth.New()
	c.BaseURL = srv.URL
	p, err := c.VersionProject(context.Background(), "v9")
	if err != nil || p != "p9" {
		t.Fatalf("project = %q err = %v", p, err)
	}
}
