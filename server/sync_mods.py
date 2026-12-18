import argparse
import hashlib
import json
import os
import subprocess
import sys
import urllib.request
from pathlib import Path

STATE_NAME = ".lukpeekong-mods.json"
SERVICE = "minecraft"
MANIFEST_LIMIT = 1024 * 1024
USER_AGENT = "lukpeekong-server/1.0"
PGREP_PATTERN = "render-episode|make.ts"
MOTD_PREFIX = "ลูกพี่ก้อง แพ็ก "


def http_get(url, timeout, limit=None):
    request = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
    with urllib.request.urlopen(request, timeout=timeout) as response:
        if limit is None:
            return response.read()
        data = response.read(limit + 1)
    if len(data) > limit:
        raise ValueError("manifest ใหญ่เกินกำหนด")
    return data


def default_fetch(url):
    return http_get(url, 60)


def load_manifest(url, fetch=None):
    if not url.lower().startswith("https://"):
        raise ValueError("manifest ต้องใช้ https เท่านั้น")
    if fetch is None:
        raw = http_get(url, 30, MANIFEST_LIMIT)
    else:
        raw = fetch(url)
    if len(raw) > MANIFEST_LIMIT:
        raise ValueError("manifest ใหญ่เกินกำหนด")
    try:
        manifest = json.loads(raw.decode("utf-8"))
    except (UnicodeDecodeError, json.JSONDecodeError) as error:
        raise ValueError("manifest อ่านไม่ได้") from error
    if not isinstance(manifest, dict):
        raise ValueError("manifest ไม่ถูกต้อง")
    version = manifest.get("packVersion")
    if not isinstance(version, int) or isinstance(version, bool) or version <= 0:
        raise ValueError("packVersion ไม่ถูกต้อง")
    if not isinstance(manifest.get("files"), list):
        raise ValueError("files ไม่ถูกต้อง")
    for item in manifest["files"]:
        if not isinstance(item, dict) or not all(
            isinstance(item.get(key), str) for key in ("path", "url", "sha512", "side")
        ):
            raise ValueError("รายการไฟล์ใน manifest ไม่ถูกต้อง")
    return manifest


def server_files(manifest):
    return [
        item
        for item in manifest["files"]
        if item.get("side") in ("both", "server") and str(item.get("path", "")).startswith("mods/")
    ]


def mod_name(item):
    name = item["path"][len("mods/"):]
    if not name or name in (".", "..") or any(ch in name for ch in "/\\:"):
        raise ValueError(f"ชื่อไฟล์ไม่ปลอดภัย: {item['path']}")
    return name


def file_sha512(path):
    digest = hashlib.sha512()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def read_state(server_dir):
    path = server_dir / STATE_NAME
    if not path.exists():
        return []
    try:
        data = json.loads(path.read_text("utf-8"))
        names = data["files"]
    except (OSError, ValueError, KeyError, TypeError):
        return []
    if not isinstance(names, list):
        return []
    return [n for n in names if isinstance(n, str)]


def write_state(server_dir, names):
    path = server_dir / STATE_NAME
    temp = server_dir / (STATE_NAME + ".tmp")
    temp.write_text(json.dumps({"files": sorted(names)}, ensure_ascii=False), "utf-8")
    os.replace(temp, path)


def sync(manifest, server_dir, fetch):
    server_dir = Path(server_dir)
    mods_dir = server_dir / "mods"
    wanted = []
    for item in server_files(manifest):
        wanted.append((mod_name(item), item))
    names = [name for name, _ in wanted]
    mods_dir.mkdir(parents=True, exist_ok=True)
    pending = []
    kept = []
    try:
        for name, item in wanted:
            dest = mods_dir / name
            expected = item["sha512"].lower()
            if dest.is_file() and file_sha512(dest) == expected:
                kept.append(name)
                continue
            data = fetch(item["url"])
            if hashlib.sha512(data).hexdigest() != expected:
                raise ValueError(f"sha512 ไม่ตรง: {name}")
            part = mods_dir / (name + ".part")
            part.write_bytes(data)
            pending.append((part, dest, name))
    except BaseException:
        for part, _, _ in pending:
            part.unlink(missing_ok=True)
        for name, _ in wanted:
            (mods_dir / (name + ".part")).unlink(missing_ok=True)
        raise
    added = []
    for part, dest, name in pending:
        os.replace(part, dest)
        added.append(name)
    removed = []
    for name in read_state(server_dir):
        if name in names:
            continue
        try:
            target = mods_dir / name
            if mod_name({"path": "mods/" + name}) == name and target.is_file():
                target.unlink()
            removed.append(name)
        except ValueError:
            continue
    write_state(server_dir, names)
    return {"added": added, "removed": removed, "kept": kept}


def run_command(cmd):
    return subprocess.run(cmd, capture_output=True, text=True)


def render_busy(runner=None):
    runner = runner or run_command
    try:
        result = runner(["pgrep", "-af", PGREP_PATTERN])
    except FileNotFoundError:
        print("ไม่พบคำสั่ง pgrep จึงตรวจงานเรนเดอร์ไม่ได้ ถือว่ากำลังเรนเดอร์", file=sys.stderr)
        return True
    if result.returncode == 1:
        return False
    if result.returncode != 0:
        print("pgrep ทำงานผิดพลาด ถือว่ากำลังเรนเดอร์", file=sys.stderr)
        return True
    ignore = {str(os.getpid()), str(os.getppid())}
    for line in (result.stdout or "").splitlines():
        line = line.strip()
        if not line:
            continue
        pid = line.split(None, 1)[0]
        if pid in ignore or "pgrep" in line:
            continue
        return True
    return False


def escape_properties(text):
    out = []
    for ch in text:
        code = ord(ch)
        if code < 128:
            out.append(ch)
        elif code > 0xFFFF:
            code -= 0x10000
            out.append("\\u%04x\\u%04x" % (0xD800 + (code >> 10), 0xDC00 + (code & 0x3FF)))
        else:
            out.append("\\u%04x" % code)
    return "".join(out)


def set_motd(server_dir, pack_version):
    path = Path(server_dir) / "server.properties"
    raw = path.read_bytes() if path.exists() else b""
    text = raw.decode("latin-1")
    eol = "\r\n" if "\r\n" in text else "\n"
    motd = "motd=" + escape_properties(MOTD_PREFIX + str(pack_version))
    lines = text.split(eol) if text else []
    for index, line in enumerate(lines):
        if line.startswith("motd="):
            lines[index] = motd
            break
    else:
        if lines and lines[-1] == "":
            lines.pop()
        lines.append(motd)
        lines.append("")
    result = eol.join(lines)
    temp = path.with_name(path.name + ".tmp")
    temp.write_bytes(result.encode("latin-1"))
    os.replace(temp, path)


def systemctl(runner, action):
    return runner(["sudo", "-n", "systemctl", action, SERVICE])


def parse_args(argv):
    parser = argparse.ArgumentParser()
    parser.add_argument("--manifest-url", required=True)
    parser.add_argument("--server-dir", required=True)
    parser.add_argument("--restart", action="store_true")
    return parser.parse_args(argv)


def do_sync(manifest, server_dir, fetch):
    result = sync(manifest, server_dir, fetch)
    set_motd(server_dir, manifest["packVersion"])
    print(
        "เสร็จแล้ว: เพิ่ม %d ลบ %d คงเดิม %d"
        % (len(result["added"]), len(result["removed"]), len(result["kept"]))
    )


def main(argv=None, runner=None, fetch=None, manifest_fetch=None):
    args = parse_args(argv)
    runner = runner or run_command
    fetch = fetch or default_fetch
    server_dir = Path(args.server_dir)
    try:
        manifest = load_manifest(args.manifest_url, manifest_fetch)
    except (ValueError, OSError) as error:
        print(f"โหลด manifest ไม่สำเร็จ: {error}", file=sys.stderr)
        return 1
    if not args.restart:
        state = runner(["systemctl", "is-active", SERVICE])
        if (state.stdout or "").strip() not in ("inactive", "failed"):
            print("เซิร์ฟไม่ได้หยุดอยู่ หยุดเซิร์ฟก่อน หรือใช้ --restart", file=sys.stderr)
            return 3
        try:
            do_sync(manifest, server_dir, fetch)
        except (ValueError, OSError) as error:
            print(f"sync ไม่สำเร็จ: {error}", file=sys.stderr)
            return 1
        return 0
    if render_busy(runner):
        print("กำลังเรนเดอร์อยู่ ยังไม่หยุดเซิร์ฟ ลองใหม่ภายหลัง", file=sys.stderr)
        return 2
    code = 0
    try:
        if systemctl(runner, "stop").returncode != 0:
            print("หยุดเซิร์ฟไม่สำเร็จ", file=sys.stderr)
            code = 1
        else:
            try:
                do_sync(manifest, server_dir, fetch)
            except (ValueError, OSError) as error:
                print(f"sync ไม่สำเร็จ: {error}", file=sys.stderr)
                code = 1
    finally:
        if systemctl(runner, "start").returncode != 0:
            print("เริ่มเซิร์ฟไม่สำเร็จ", file=sys.stderr)
            code = 1
    return code


if __name__ == "__main__":
    sys.exit(main())
