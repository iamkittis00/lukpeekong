package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tnze/go-mc/nbt"
)

type testServer map[string]any

func writeServersFixture(t *testing.T, path string, servers []testServer, extra map[string]any) {
	t.Helper()
	list := make([]map[string]any, 0, len(servers))
	for _, s := range servers {
		list = append(list, s)
	}
	root := map[string]any{"servers": list}
	for k, v := range extra {
		root[k] = v
	}
	data, err := nbt.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readServersRaw(t *testing.T, path string) (map[string]nbt.RawMessage, []map[string]nbt.RawMessage) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]nbt.RawMessage
	if err := nbt.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	var list []map[string]nbt.RawMessage
	if err := root["servers"].Unmarshal(&list); err != nil {
		t.Fatal(err)
	}
	return root, list
}

func rawString(t *testing.T, m nbt.RawMessage) string {
	t.Helper()
	var s string
	if err := m.Unmarshal(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func namesIPs(t *testing.T, list []map[string]nbt.RawMessage) []string {
	t.Helper()
	var out []string
	for _, e := range list {
		out = append(out, rawString(t, e["name"])+"|"+rawString(t, e["ip"]))
	}
	return out
}

func strictEqual(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", got, want)
	}
}

func noStray(t *testing.T, dir string, allowed ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		ok := false
		for _, a := range allowed {
			if e.Name() == a || (strings.HasSuffix(a, "*") && strings.HasPrefix(e.Name(), strings.TrimSuffix(a, "*"))) {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("stray file %s", e.Name())
		}
	}
}

func TestUpsertServerCreates(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "servers.dat")
	if err := UpsertServer(p, "ลูกพี่ก้อง", "1.2.3.4:25565", ""); err != nil {
		t.Fatal(err)
	}
	_, list := readServersRaw(t, p)
	strictEqual(t, namesIPs(t, list), []string{"ลูกพี่ก้อง|1.2.3.4:25565"})
	noStray(t, dir, "servers.dat")
}

func TestUpsertServerCreatesMissingDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "servers.dat")
	if err := UpsertServer(p, "a", "b", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertServerKeepsOthers(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "servers.dat")
	writeServersFixture(t, p, []testServer{
		{"name": "A", "ip": "a.example:25565"},
		{"name": "B", "ip": "b.example:25565"},
	}, nil)
	if err := UpsertServer(p, "ลูกพี่ก้อง", "1.2.3.4:25565", ""); err != nil {
		t.Fatal(err)
	}
	_, list := readServersRaw(t, p)
	strictEqual(t, namesIPs(t, list), []string{"A|a.example:25565", "B|b.example:25565", "ลูกพี่ก้อง|1.2.3.4:25565"})
}

func TestUpsertServerUpdatesAddress(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "servers.dat")
	writeServersFixture(t, p, []testServer{
		{"name": "A", "ip": "a.example:25565"},
		{"name": "ลูกพี่ก้อง", "ip": "old:25565"},
	}, nil)
	if err := UpsertServer(p, "ลูกพี่ก้อง", "new:25565", "old:25565"); err != nil {
		t.Fatal(err)
	}
	_, list := readServersRaw(t, p)
	strictEqual(t, namesIPs(t, list), []string{"A|a.example:25565", "ลูกพี่ก้อง|new:25565"})
}

func TestUpsertServerPreservesUnknownFields(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "servers.dat")
	writeServersFixture(t, p, []testServer{
		{"name": "A", "ip": "a.example:25565", "icon": "BASE64ICON", "acceptTextures": int8(1), "hidden": int8(0)},
		{"name": "ลูกพี่ก้อง", "ip": "old:25565", "icon": "MYICON", "acceptTextures": int8(1)},
	}, map[string]any{"extraRoot": int32(7)})
	if err := UpsertServer(p, "ลูกพี่ก้อง", "new:25565", "old:25565"); err != nil {
		t.Fatal(err)
	}
	root, list := readServersRaw(t, p)
	if len(list) != 2 {
		t.Fatalf("len %d", len(list))
	}
	if rawString(t, list[0]["icon"]) != "BASE64ICON" || list[0]["acceptTextures"].Data[0] != 1 || list[0]["hidden"].Type != nbt.TagByte {
		t.Fatalf("first entry damaged: %v", list[0])
	}
	if rawString(t, list[1]["icon"]) != "MYICON" || list[1]["acceptTextures"].Data[0] != 1 {
		t.Fatalf("matched entry lost fields: %v", list[1])
	}
	if rawString(t, list[1]["ip"]) != "new:25565" {
		t.Fatal("ip not updated")
	}
	if _, ok := root["extraRoot"]; !ok {
		t.Fatal("root field lost")
	}
}

func TestUpsertServerMatchOrder(t *testing.T) {
	cases := []struct {
		name     string
		servers  []testServer
		previous string
		want     []string
	}{
		{
			"previous beats address and name",
			[]testServer{
				{"name": "ลูกพี่ก้อง", "ip": "new:1"},
				{"name": "X", "ip": "old:1"},
			},
			"old:1",
			[]string{"ลูกพี่ก้อง|new:1", "ลูกพี่ก้อง|new:1"},
		},
		{
			"address beats name",
			[]testServer{
				{"name": "ลูกพี่ก้อง", "ip": "other:1"},
				{"name": "Y", "ip": "new:1"},
			},
			"",
			[]string{"ลูกพี่ก้อง|other:1", "ลูกพี่ก้อง|new:1"},
		},
		{
			"name last",
			[]testServer{
				{"name": "Z", "ip": "z:1"},
				{"name": "ลูกพี่ก้อง", "ip": "stale:1"},
			},
			"",
			[]string{"Z|z:1", "ลูกพี่ก้อง|new:1"},
		},
		{
			"first of several matches only",
			[]testServer{
				{"name": "ลูกพี่ก้อง", "ip": "a:1"},
				{"name": "ลูกพี่ก้อง", "ip": "b:1"},
			},
			"",
			[]string{"ลูกพี่ก้อง|new:1", "ลูกพี่ก้อง|b:1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "servers.dat")
			writeServersFixture(t, p, c.servers, nil)
			if err := UpsertServer(p, "ลูกพี่ก้อง", "new:1", c.previous); err != nil {
				t.Fatal(err)
			}
			_, list := readServersRaw(t, p)
			strictEqual(t, namesIPs(t, list), c.want)
		})
	}
}

func TestUpsertServerBrokenFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "servers.dat")
	junk := []byte("this is not nbt at all")
	if err := os.WriteFile(p, junk, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpsertServer(p, "ลูกพี่ก้อง", "1.2.3.4:25565", ""); err != nil {
		t.Fatal(err)
	}
	_, list := readServersRaw(t, p)
	strictEqual(t, namesIPs(t, list), []string{"ลูกพี่ก้อง|1.2.3.4:25565"})
	matches, _ := filepath.Glob(filepath.Join(dir, "servers.dat.broken-*"))
	if len(matches) != 1 {
		t.Fatalf("broken backups %v", matches)
	}
	got, _ := os.ReadFile(matches[0])
	if string(got) != string(junk) {
		t.Fatal("backup content differs")
	}
	noStray(t, dir, "servers.dat", "servers.dat.broken-*")
}

func TestRemoveServer(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "servers.dat")
	writeServersFixture(t, p, []testServer{
		{"name": "A", "ip": "a:1"},
		{"name": "ลูกพี่ก้อง", "ip": "x:1", "icon": "I"},
		{"name": "ลูกพี่ก้อง", "ip": "y:1"},
	}, nil)
	if err := RemoveServer(p, "x:1"); err != nil {
		t.Fatal(err)
	}
	_, list := readServersRaw(t, p)
	strictEqual(t, namesIPs(t, list), []string{"A|a:1", "ลูกพี่ก้อง|y:1"})
	if err := RemoveServer(p, "nothing:1"); err != nil {
		t.Fatal(err)
	}
	_, list = readServersRaw(t, p)
	if len(list) != 2 {
		t.Fatal("removed wrongly")
	}
}

func TestRemoveServerMissingFile(t *testing.T) {
	dir := t.TempDir()
	if err := RemoveServer(filepath.Join(dir, "servers.dat"), "x:1"); err != nil {
		t.Fatal(err)
	}
	noStray(t, dir)
}
