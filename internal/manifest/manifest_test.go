package manifest

import (
	"strings"
	"testing"
)

var hash = strings.Repeat("a", 128)

func validJSON(file string) string {
	return `{
  "packVersion": 1,
  "minecraft": "1.21.1",
  "fabricLoader": "0.16.9",
  "installerMinVersion": "1.0.0",
  "installerUrl": "https://example.com/installer.exe",
  "server": {"name": "ลูกพี่ก้อง", "address": "example.com:25565"},
  "files": [` + file + `],
  "overrides": {"url": "https://example.com/o.zip", "sha512": "` + hash + `", "size": 10}
}`
}

func fileJSON(path, side, url, sha string) string {
	return `{"slug":"x","path":"` + path + `","url":"` + url + `","sha512":"` + sha + `","side":"` + side + `","size":5}`
}

func TestParseValid(t *testing.T) {
	two := fileJSON("mods/a.jar", "both", "https://example.com/a.jar", hash) + "," +
		fileJSON("resourcepacks/b.zip", "client", "https://example.com/b.zip", hash)
	m, err := Parse(strings.NewReader(validJSON(two)))
	if err != nil {
		t.Fatal(err)
	}
	if m.PackVersion != 1 || m.Minecraft != "1.21.1" || m.Server.Name != "ลูกพี่ก้อง" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if len(m.Files) != 2 {
		t.Fatalf("files = %d", len(m.Files))
	}
}

func TestParseRejects(t *testing.T) {
	ok := fileJSON("mods/a.jar", "both", "https://example.com/a.jar", hash)
	cases := map[string]string{
		"packVersion zero": strings.Replace(validJSON(ok), `"packVersion": 1`, `"packVersion": 0`, 1),
		"minecraft empty":  strings.Replace(validJSON(ok), `"minecraft": "1.21.1"`, `"minecraft": ""`, 1),
		"bad sha":          validJSON(fileJSON("mods/a.jar", "both", "https://example.com/a.jar", "zz")),
		"dotdot path":      validJSON(fileJSON("mods/../x.jar", "both", "https://example.com/a.jar", hash)),
		"config path":      validJSON(fileJSON("config/a.json", "both", "https://example.com/a.jar", hash)),
		"bad side":         validJSON(fileJSON("mods/a.jar", "x", "https://example.com/a.jar", hash)),
		"backslash path":   validJSON(fileJSON("mods\\\\x.jar", "both", "https://example.com/a.jar", hash)),
		"http url":         validJSON(fileJSON("mods/a.jar", "both", "http://example.com/a.jar", hash)),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(body)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestForClientForServer(t *testing.T) {
	m := &Manifest{Files: []File{
		{Slug: "b", Side: SideBoth},
		{Slug: "c", Side: SideClient},
		{Slug: "s", Side: SideServer},
	}}
	c := m.ForClient()
	if len(c) != 2 || c[0].Slug != "b" || c[1].Slug != "c" {
		t.Fatalf("client = %+v", c)
	}
	s := m.ForServer()
	if len(s) != 2 || s[0].Slug != "b" || s[1].Slug != "s" {
		t.Fatalf("server = %+v", s)
	}
}
