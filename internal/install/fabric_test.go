package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeObject(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func versionFile(p Paths) string {
	return filepath.Join(p.MinecraftDir, "versions", VersionID, VersionID+".json")
}

func jvmArgs(t *testing.T, m map[string]any) []any {
	t.Helper()
	args, ok := m["arguments"].(map[string]any)
	if !ok {
		t.Fatal("no arguments")
	}
	jvm, ok := args["jvm"].([]any)
	if !ok {
		t.Fatal("no jvm")
	}
	return jvm
}

func TestWriteFabricVersion(t *testing.T) {
	p := NewPaths(t.TempDir())
	src := readTestdata(t, "fabric_profile.json")
	if err := WriteFabricVersion(p, src); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(versionFile(p))
	if err != nil {
		t.Fatal(err)
	}
	got, want := decodeObject(t, data), decodeObject(t, src)
	if got["id"] != VersionID {
		t.Fatalf("id = %v", got["id"])
	}
	if got["inheritsFrom"] != "1.21.1" || got["mainClass"] != want["mainClass"] {
		t.Fatal("inheritsFrom or mainClass changed")
	}
	gl, wl := got["libraries"].([]any), want["libraries"].([]any)
	if len(gl) != len(wl) || len(wl) == 0 {
		t.Fatalf("libraries %d vs %d", len(gl), len(wl))
	}
	for i := range wl {
		if gl[i].(map[string]any)["name"] != wl[i].(map[string]any)["name"] {
			t.Fatalf("library %d changed", i)
		}
	}
	gj, wj := jvmArgs(t, got), jvmArgs(t, want)
	if len(gj) != len(wj)+1 {
		t.Fatalf("jvm len %d vs %d", len(gj), len(wj))
	}
	for i := range wj {
		if gj[i] != wj[i] {
			t.Fatalf("jvm %d changed", i)
		}
	}
	if gj[len(gj)-1] != "-Dfabric.addMods="+p.PackModsDir {
		t.Fatalf("last jvm = %v", gj[len(gj)-1])
	}
	if _, err := os.Stat(versionFile(p) + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp file left behind")
	}
}

func TestWriteFabricVersionThaiPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "สมชาย ใจดี", "AppData Roaming", ".minecraft")
	p := NewPaths(root)
	if err := WriteFabricVersion(p, readTestdata(t, "fabric_profile.json")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(versionFile(p))
	if err != nil {
		t.Fatal(err)
	}
	jvm := jvmArgs(t, decodeObject(t, data))
	if jvm[len(jvm)-1] != "-Dfabric.addMods="+p.PackModsDir {
		t.Fatalf("last jvm = %v", jvm[len(jvm)-1])
	}
}

func TestWriteFabricVersionCreatesJvmWhenAbsent(t *testing.T) {
	p := NewPaths(t.TempDir())
	src := []byte(`{"id":"x","inheritsFrom":"1.21.1","libraries":[]}`)
	if err := WriteFabricVersion(p, src); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(versionFile(p))
	m := decodeObject(t, data)
	jvm := jvmArgs(t, m)
	if len(jvm) != 1 || jvm[0] != "-Dfabric.addMods="+p.PackModsDir {
		t.Fatalf("jvm = %v", jvm)
	}
	if m["id"] != VersionID {
		t.Fatal("id not set")
	}
}

func TestWriteFabricVersionKeepsFieldBytes(t *testing.T) {
	p := NewPaths(t.TempDir())
	src := []byte(`{"id":"x","extra":{"n":1.50,"s":"a<b>&c"},"arguments":{"game":["--x"],"jvm":[{"rules":[],"value":"v"}]}}`)
	if err := WriteFabricVersion(p, src); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(versionFile(p))
	if !bytes.Contains(data, []byte(`{"n":1.50,"s":"a<b>&c"}`)) || !bytes.Contains(data, []byte(`"game":["--x"]`)) || !bytes.Contains(data, []byte(`{"rules":[],"value":"v"}`)) {
		t.Fatalf("fields not preserved: %s", data)
	}
}

func TestWriteFabricVersionRejectsBadInput(t *testing.T) {
	p := NewPaths(t.TempDir())
	for _, in := range []string{``, `[]`, `not json`, `{"id":""}`} {
		err := WriteFabricVersion(p, []byte(in))
		var ue *UserError
		if !errors.As(err, &ue) || ue.Code != CodeManifestInvalid {
			t.Fatalf("input %q: err = %v", in, err)
		}
	}
	if _, err := os.Stat(versionFile(p)); !os.IsNotExist(err) {
		t.Fatal("file written for bad input")
	}
}

func TestFetchFabricProfile(t *testing.T) {
	body := readTestdata(t, "fabric_profile.json")
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write(body)
	}))
	defer srv.Close()
	got, err := FetchFabricProfile(context.Background(), srv.Client(), srv.URL, "1.21.1", "0.20.1")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v2/versions/loader/1.21.1/0.20.1/profile/json" {
		t.Fatalf("path = %s", gotPath)
	}
	if string(got) != string(body) {
		t.Fatal("body differs")
	}
}

func TestFetchFabricProfileErrors(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		code    string
	}{
		{"404", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, CodeNoNetwork},
		{"500", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, CodeNoNetwork},
		{"html", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html></html>")) }, CodeManifestInvalid},
		{"array", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("[]")) }, CodeManifestInvalid},
		{"noid", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"id":""}`)) }, CodeManifestInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(c.handler)
			defer srv.Close()
			_, err := FetchFabricProfile(context.Background(), srv.Client(), srv.URL, "1.21.1", "0.20.1")
			var ue *UserError
			if !errors.As(err, &ue) || ue.Code != c.code {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestFetchFabricProfileTransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	_, err := FetchFabricProfile(context.Background(), http.DefaultClient, url, "1.21.1", "0.20.1")
	var ue *UserError
	if !errors.As(err, &ue) || ue.Code != CodeNoNetwork {
		t.Fatalf("err = %v", err)
	}
}
