import hashlib
import json
import os
import re
import subprocess
from pathlib import Path
from types import SimpleNamespace

import pytest

import sync_mods


def sha(data):
    return hashlib.sha512(data).hexdigest()


def entry(name, data, side="both", folder="mods"):
    return {
        "slug": name,
        "path": f"{folder}/{name}",
        "url": f"https://cdn.example/{name}",
        "sha512": sha(data),
        "side": side,
        "size": len(data),
    }


def manifest_of(files, version=3):
    return {"packVersion": version, "files": files}


def make_fetch(blobs):
    def fetch(url):
        return blobs[url]

    return fetch


def parts(root):
    return [p for p in root.rglob("*.part")]


def java_unescape(text):
    return re.sub(r"\\u([0-9a-fA-F]{4})", lambda m: chr(int(m.group(1), 16)), text)


def test_server_files_filters_side():
    files = [
        entry("a.jar", b"a", "both"),
        entry("b.jar", b"b", "server"),
        entry("c.jar", b"c", "client"),
        entry("d.zip", b"d", "both", "resourcepacks"),
    ]
    got = sync_mods.server_files(manifest_of(files))
    assert [f["slug"] for f in got] == ["a.jar", "b.jar"]


def test_sync_adds_and_verifies(tmp_path):
    a, b = b"AAA", b"BBB"
    files = [entry("a.jar", a), entry("b.jar", b)]
    fetch = make_fetch({files[0]["url"]: a, files[1]["url"]: b})
    result = sync_mods.sync(manifest_of(files), tmp_path, fetch)
    assert sorted(result["added"]) == ["a.jar", "b.jar"]
    assert result["removed"] == []
    assert (tmp_path / "mods" / "a.jar").read_bytes() == a
    assert (tmp_path / "mods" / "b.jar").read_bytes() == b
    state = json.loads((tmp_path / ".lukpeekong-mods.json").read_text("utf-8"))
    assert sorted(state["files"]) == ["a.jar", "b.jar"]
    assert parts(tmp_path) == []


def test_sync_hash_mismatch_raises_and_leaves_no_file(tmp_path):
    files = [entry("a.jar", b"good")]
    fetch = make_fetch({files[0]["url"]: b"evil"})
    with pytest.raises(ValueError):
        sync_mods.sync(manifest_of(files), tmp_path, fetch)
    assert not (tmp_path / "mods" / "a.jar").exists()
    assert parts(tmp_path) == []
    assert not (tmp_path / ".lukpeekong-mods.json").exists()


def test_sync_removes_only_tracked(tmp_path):
    old, new, foreign = b"old", b"new", b"mine"
    old_entry = entry("old.jar", old)
    sync_mods.sync(manifest_of([old_entry]), tmp_path, make_fetch({old_entry["url"]: old}))
    (tmp_path / "mods" / "foreign.jar").write_bytes(foreign)
    new_entry = entry("new.jar", new)
    result = sync_mods.sync(manifest_of([new_entry]), tmp_path, make_fetch({new_entry["url"]: new}))
    assert result["removed"] == ["old.jar"]
    assert result["added"] == ["new.jar"]
    assert not (tmp_path / "mods" / "old.jar").exists()
    assert (tmp_path / "mods" / "new.jar").exists()
    assert (tmp_path / "mods" / "foreign.jar").read_bytes() == foreign


def test_sync_idempotent(tmp_path):
    data = b"data"
    e = entry("a.jar", data)
    calls = []

    def fetch(url):
        calls.append(url)
        return data

    sync_mods.sync(manifest_of([e]), tmp_path, fetch)
    calls.clear()
    result = sync_mods.sync(manifest_of([e]), tmp_path, fetch)
    assert result == {"added": [], "removed": [], "kept": ["a.jar"]}
    assert calls == []


def test_sync_redownloads_corrupted_existing(tmp_path):
    data = b"data"
    e = entry("a.jar", data)
    sync_mods.sync(manifest_of([e]), tmp_path, make_fetch({e["url"]: data}))
    (tmp_path / "mods" / "a.jar").write_bytes(b"broken")
    result = sync_mods.sync(manifest_of([e]), tmp_path, make_fetch({e["url"]: data}))
    assert result["added"] == ["a.jar"]
    assert (tmp_path / "mods" / "a.jar").read_bytes() == data


@pytest.mark.parametrize(
    "name", ["../evil.jar", "sub/evil.jar", "sub\\evil.jar", "c:evil.jar", "..", ".", ""]
)
def test_sync_rejects_unsafe_names_before_writing(tmp_path, name):
    good = entry("good.jar", b"good")
    bad = entry("x.jar", b"x")
    bad["path"] = "mods/" + name
    fetch = make_fetch({good["url"]: b"good", bad["url"]: b"x"})
    with pytest.raises(ValueError):
        sync_mods.sync(manifest_of([good, bad]), tmp_path, fetch)
    assert not (tmp_path / "mods").exists() or list((tmp_path / "mods").iterdir()) == []
    assert not (tmp_path / ".lukpeekong-mods.json").exists()
    assert not (tmp_path.parent / "evil.jar").exists()


def test_phase_one_failure_leaves_mods_and_state_untouched(tmp_path):
    old = b"old"
    old_entry = entry("old.jar", old)
    sync_mods.sync(manifest_of([old_entry]), tmp_path, make_fetch({old_entry["url"]: old}))
    state_before = (tmp_path / ".lukpeekong-mods.json").read_bytes()
    first = entry("first.jar", b"first")
    second = entry("second.jar", b"second")

    def fetch(url):
        if url == second["url"]:
            raise OSError("network down")
        return b"first"

    with pytest.raises(OSError):
        sync_mods.sync(manifest_of([first, second]), tmp_path, fetch)
    assert sorted(p.name for p in (tmp_path / "mods").iterdir()) == ["old.jar"]
    assert (tmp_path / ".lukpeekong-mods.json").read_bytes() == state_before
    assert parts(tmp_path) == []


def test_phase_one_hash_failure_after_good_download_leaves_no_part(tmp_path):
    first = entry("first.jar", b"first")
    second = entry("second.jar", b"second")
    fetch = make_fetch({first["url"]: b"first", second["url"]: b"tampered"})
    with pytest.raises(ValueError):
        sync_mods.sync(manifest_of([first, second]), tmp_path, fetch)
    assert not (tmp_path / "mods" / "first.jar").exists()
    assert parts(tmp_path) == []


def test_set_motd_replaces_only_motd(tmp_path):
    original = (
        "#Minecraft server properties\n"
        "difficulty=hard\n"
        "motd=A Minecraft Server\n"
        "pvp=true\n"
        "level-name=โลก\n"
    ).encode("utf-8")
    path = tmp_path / "server.properties"
    path.write_bytes(original)
    sync_mods.set_motd(tmp_path, 3)
    got = path.read_bytes()
    lines = got.split(b"\n")
    orig_lines = original.split(b"\n")
    assert lines[:2] == orig_lines[:2]
    assert lines[3:] == orig_lines[3:]
    assert lines[2].startswith(b"motd=")
    assert lines[2].isascii()
    value = java_unescape(lines[2][len(b"motd="):].decode("ascii"))
    assert value == "ลูกพี่ก้อง แพ็ก 3"


def test_set_motd_appends_when_missing_and_keeps_crlf(tmp_path):
    original = b"difficulty=hard\r\npvp=true\r\n"
    path = tmp_path / "server.properties"
    path.write_bytes(original)
    sync_mods.set_motd(tmp_path, 7)
    got = path.read_bytes()
    assert got.startswith(original)
    tail = got[len(original):]
    assert tail.endswith(b"\r\n")
    assert java_unescape(tail[len(b"motd="):-2].decode("ascii")) == "ลูกพี่ก้อง แพ็ก 7"
    assert b"\n" not in got.replace(b"\r\n", b"")


def test_set_motd_appends_when_no_trailing_newline(tmp_path):
    path = tmp_path / "server.properties"
    path.write_bytes(b"pvp=true")
    sync_mods.set_motd(tmp_path, 1)
    lines = path.read_bytes().split(b"\n")
    assert lines[0] == b"pvp=true"
    assert lines[1].startswith(b"motd=")


def test_set_motd_creates_file_when_absent(tmp_path):
    sync_mods.set_motd(tmp_path, 2)
    text = (tmp_path / "server.properties").read_bytes().decode("ascii")
    assert java_unescape(text.strip().split("=", 1)[1]) == "ลูกพี่ก้อง แพ็ก 2"


def runner_returning(code, out=""):
    calls = []

    def run(cmd):
        calls.append(list(cmd))
        return SimpleNamespace(returncode=code, stdout=out)

    run.calls = calls
    return run


def test_render_busy_ignores_self():
    me, parent = os.getpid(), os.getppid()
    out = (
        f"{me} python sync_mods.py render-episode\n"
        f"{parent} bash -c render-episode\n"
        f"99999 pgrep -af render-episode|make.ts\n"
    )
    assert sync_mods.render_busy(runner_returning(0, out)) is False


def test_render_busy_true_for_other_process():
    out = f"{os.getpid()} self render-episode\n4242 node make.ts --ep 5\n"
    assert sync_mods.render_busy(runner_returning(0, out)) is True


def test_render_busy_no_match_exit_one():
    assert sync_mods.render_busy(runner_returning(1, "")) is False


def test_render_busy_pgrep_missing_fails_closed(capsys):
    def run(cmd):
        raise FileNotFoundError("pgrep")

    assert sync_mods.render_busy(run) is True
    assert "pgrep" in capsys.readouterr().err


@pytest.mark.parametrize("code", [2, 3, 127])
def test_render_busy_pgrep_error_fails_closed(code, capsys):
    assert sync_mods.render_busy(runner_returning(code, "")) is True
    assert "pgrep" in capsys.readouterr().err


def test_render_busy_uses_no_shell(monkeypatch):
    seen = {}

    def fake_run(cmd, **kwargs):
        seen["cmd"] = cmd
        seen["kwargs"] = kwargs
        return SimpleNamespace(returncode=1, stdout="")

    monkeypatch.setattr(subprocess, "run", fake_run)
    sync_mods.render_busy()
    assert seen["cmd"] == ["pgrep", "-af", "render-episode|make.ts"]
    assert not seen["kwargs"].get("shell")


def valid_manifest_bytes(**overrides):
    data = {"packVersion": 4, "files": []}
    data.update(overrides)
    return json.dumps(data).encode("utf-8")


def test_load_manifest_ok():
    got = sync_mods.load_manifest("https://example.com/m.json", lambda url: valid_manifest_bytes())
    assert got["packVersion"] == 4


@pytest.mark.parametrize("url", ["http://example.com/m.json", "file:///etc/passwd", "ftp://x/y"])
def test_load_manifest_requires_https(url):
    with pytest.raises(ValueError):
        sync_mods.load_manifest(url, lambda u: valid_manifest_bytes())


@pytest.mark.parametrize(
    "body",
    [
        b"not json",
        json.dumps({"packVersion": 0, "files": []}).encode(),
        json.dumps({"packVersion": "3", "files": []}).encode(),
        json.dumps({"packVersion": True, "files": []}).encode(),
        json.dumps({"packVersion": 3}).encode(),
        json.dumps({"packVersion": 3, "files": {}}).encode(),
        json.dumps([1, 2]).encode(),
    ],
)
def test_load_manifest_rejects_invalid(body):
    with pytest.raises(ValueError):
        sync_mods.load_manifest("https://example.com/m.json", lambda u: body)


def test_load_manifest_rejects_oversize():
    big = valid_manifest_bytes(pad="x" * (1024 * 1024 + 10))
    with pytest.raises(ValueError):
        sync_mods.load_manifest("https://example.com/m.json", lambda u: big)


class Env:
    def __init__(self, tmp_path, active=1, busy_out="", stop_code=0, start_code=0):
        self.tmp_path = tmp_path
        self.calls = []
        self.active = active
        self.busy_out = busy_out
        self.stop_code = stop_code
        self.start_code = start_code
        self.data = b"jar"
        self.entry = entry("a.jar", self.data)

    def runner(self, cmd):
        self.calls.append(list(cmd))
        if cmd[:2] == ["pgrep", "-af"]:
            return SimpleNamespace(returncode=0 if self.busy_out else 1, stdout=self.busy_out)
        if "is-active" in cmd:
            if isinstance(self.active, str):
                return SimpleNamespace(returncode=3, stdout=self.active + "\n")
            return SimpleNamespace(returncode=0 if self.active == 0 else 3, stdout="active\n" if self.active == 0 else "inactive\n")
        if "stop" in cmd:
            return SimpleNamespace(returncode=self.stop_code, stdout="")
        if "start" in cmd:
            return SimpleNamespace(returncode=self.start_code, stdout="")
        raise AssertionError(cmd)

    def fetch(self, url):
        if url.endswith("manifest.json"):
            return json.dumps(manifest_of([self.entry], 5)).encode()
        return self.data

    def run(self, *extra):
        args = ["--manifest-url", "https://example.com/manifest.json", "--server-dir", str(self.tmp_path), *extra]
        return sync_mods.main(args, runner=self.runner, fetch=self.fetch, manifest_fetch=self.manifest_fetch)

    def manifest_fetch(self, url):
        return json.dumps(manifest_of([self.entry], 5)).encode()

    def systemctl(self):
        return [c[3] for c in self.calls if c[:3] == ["sudo", "-n", "systemctl"]]


def test_main_restart_busy_exits_2_and_stops_nothing(tmp_path, capsys):
    env = Env(tmp_path, busy_out="4242 node make.ts\n")
    assert env.run("--restart") == 2
    assert env.systemctl() == []
    assert capsys.readouterr().err != ""
    assert not (tmp_path / "mods").exists()


def test_main_restart_success_orders_stop_sync_start(tmp_path):
    env = Env(tmp_path)
    assert env.run("--restart") == 0
    assert env.systemctl() == ["stop", "start"]
    assert (tmp_path / "mods" / "a.jar").read_bytes() == env.data
    motd = (tmp_path / "server.properties").read_bytes().decode("ascii")
    assert java_unescape(motd.strip().split("=", 1)[1]) == "ลูกพี่ก้อง แพ็ก 5"


def test_main_restart_sync_error_exits_1_and_still_starts(tmp_path):
    env = Env(tmp_path)
    env.entry = dict(env.entry, sha512="0" * 128)
    assert env.run("--restart") == 1
    assert env.systemctl() == ["stop", "start"]
    assert not (tmp_path / "mods" / "a.jar").exists()
    assert not (tmp_path / "server.properties").exists()


def test_main_restart_stop_failure_exits_1_and_still_starts(tmp_path):
    env = Env(tmp_path, stop_code=1)
    assert env.run("--restart") == 1
    assert env.systemctl() == ["stop", "start"]
    assert not (tmp_path / "mods").exists()


def test_main_restart_start_failure_exits_1(tmp_path):
    env = Env(tmp_path, start_code=1)
    assert env.run("--restart") == 1


def test_main_manifest_failure_does_not_stop_server(tmp_path):
    env = Env(tmp_path)
    env.manifest_fetch = lambda url: b"garbage"
    assert env.run("--restart") == 1
    assert env.systemctl() == []


def test_main_without_restart_refuses_when_active(tmp_path, capsys):
    env = Env(tmp_path, active=0)
    assert env.run() == 3
    assert env.systemctl() == []
    assert not (tmp_path / "mods").exists()
    assert capsys.readouterr().err != ""


def test_main_without_restart_syncs_when_stopped(tmp_path):
    env = Env(tmp_path, active=1)
    assert env.run() == 0
    assert env.systemctl() == []
    assert (tmp_path / "mods" / "a.jar").exists()
    assert (tmp_path / "server.properties").exists()


@pytest.mark.parametrize("state", ["activating", "deactivating", "reloading", "unknown"])
def test_main_without_restart_refuses_transitional_states(tmp_path, state):
    env = Env(tmp_path, active=state)
    assert env.run() == 3
    assert not (tmp_path / "mods").exists()


def test_main_without_restart_syncs_when_failed(tmp_path):
    env = Env(tmp_path, active="failed")
    assert env.run() == 0


@pytest.mark.parametrize(
    "item",
    [
        "text",
        {"path": "mods/a.jar", "url": "https://x/a", "side": "both"},
        {"path": "mods/a.jar", "sha512": "0" * 128, "side": "both"},
        {"path": 5, "url": "https://x/a", "sha512": "0" * 128, "side": "both"},
    ],
)
def test_load_manifest_rejects_bad_items(item):
    body = json.dumps({"packVersion": 3, "files": [item]}).encode()
    with pytest.raises(ValueError):
        sync_mods.load_manifest("https://example.com/m.json", lambda u: body)


def test_main_bad_manifest_item_exits_1_without_traceback(tmp_path, capsys):
    env = Env(tmp_path)
    env.manifest_fetch = lambda url: json.dumps({"packVersion": 3, "files": [{"path": "mods/a.jar"}]}).encode()
    assert env.run("--restart") == 1
    assert env.systemctl() == []
    assert "Traceback" not in capsys.readouterr().err


def test_main_real_manifest_path_uses_30s_timeout_and_bounded_read(tmp_path, monkeypatch):
    seen = {}
    body = valid_manifest_bytes()

    class FakeResponse:
        def __enter__(self):
            return self

        def __exit__(self, *exc):
            return False

        def read(self, size=-1):
            seen["size"] = size
            return body

    def fake_urlopen(request, timeout=None):
        seen["timeout"] = timeout
        return FakeResponse()

    monkeypatch.setattr(sync_mods.urllib.request, "urlopen", fake_urlopen)
    env = Env(tmp_path, active=1)
    args = ["--manifest-url", "https://example.com/manifest.json", "--server-dir", str(tmp_path)]
    assert sync_mods.main(args, runner=env.runner, fetch=env.fetch) == 0
    assert seen["timeout"] == 30
    assert seen["size"] == 1024 * 1024 + 1
