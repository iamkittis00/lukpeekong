#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="${ENV_FILE:-$SCRIPT_DIR/.env.server}"
UNIT_FILE="${UNIT_FILE:-/etc/systemd/system/minecraft.service}"
SERVICE="minecraft"
DEFAULT_MANIFEST_URL="https://github.com/iamkittis00/lukpeekong/releases/latest/download/manifest.json"
INSTALLER_META="https://meta.fabricmc.net/v2/versions/installer"
USER_AGENT="lukpeekong-server/1.0"

fail() {
  echo "$1" >&2
  exit 1
}

RENDER_ONLY=0
case "${1:-}" in
  "") ;;
  --render-unit-only) RENDER_ONLY=1 ;;
  *) fail "ไม่รู้จักตัวเลือก $1" ;;
esac

[ -f "$ENV_FILE" ] || fail "ไม่พบไฟล์ตั้งค่า $ENV_FILE"
set -a
. "$ENV_FILE"
set +a

for name in SERVER_DIR OLD_SERVER_DIR JAVA_BIN SERVER_USER; do
  value="${!name:-}"
  if [ -z "$value" ] || [ "$value" = "changeme" ]; then
    fail "ยังไม่ได้ตั้งค่า $name ใน $ENV_FILE"
  fi
  case "$value" in
    *[[:space:]]* | *%*) fail "ค่า $name ต้องไม่มีช่องว่างหรือเครื่องหมาย %" ;;
    *@*) fail "ค่า $name มีอักขระที่ใช้ไม่ได้" ;;
  esac
done
SERVER_DIR="${SERVER_DIR%/}"
OLD_SERVER_DIR="${OLD_SERVER_DIR%/}"
case "$SERVER_DIR" in
  /?*) ;;
  *) fail "SERVER_DIR ต้องเป็น path เต็ม" ;;
esac
[ "$SERVER_DIR" != "$OLD_SERVER_DIR" ] || fail "SERVER_DIR ต้องไม่ใช่โฟลเดอร์เซิร์ฟเดิม"
if [ "${MANIFEST_URL:-}" = "changeme" ]; then
  fail "ยังไม่ได้ตั้งค่า MANIFEST_URL ใน $ENV_FILE"
fi
MANIFEST_URL="${MANIFEST_URL:-$DEFAULT_MANIFEST_URL}"

command -v python3 >/dev/null || fail "ไม่พบ python3"
command -v curl >/dev/null || fail "ไม่พบ curl"
[ -x "$JAVA_BIN" ] || fail "ไม่พบ java ที่ $JAVA_BIN"

render_unit() {
  unit="$(<"$SCRIPT_DIR/templates/minecraft.service.in")"
  unit="${unit//@SERVER_DIR@/"$SERVER_DIR"}"
  unit="${unit//@SERVER_USER@/"$SERVER_USER"}"
  unit="${unit//@JAVA_BIN@/"$JAVA_BIN"}"
  printf "%s\n" "$unit" > "$SERVER_DIR/minecraft.service.new.tmp"
  mv -f "$SERVER_DIR/minecraft.service.new.tmp" "$SERVER_DIR/minecraft.service.new"
}

if [ "$RENDER_ONLY" = 1 ]; then
  [ -d "$SERVER_DIR" ] || fail "ไม่พบโฟลเดอร์ $SERVER_DIR"
  render_unit
  echo "เขียน unit ใหม่ไว้ที่ $SERVER_DIR/minecraft.service.new แล้ว"
  exit 0
fi

[ -r "$UNIT_FILE" ] || fail "อ่าน $UNIT_FILE ไม่ได้"

unit_uses_server_dir() {
  sed -n "s/^[[:space:]]*WorkingDirectory=[[:space:]]*//p" "$UNIT_FILE" | sed "s:/*[[:space:]]*\$::" | grep -xF "$SERVER_DIR" >/dev/null
}

if unit_uses_server_dir && [ "$(systemctl is-active "$SERVICE" 2>/dev/null || true)" = "active" ]; then
  fail "เซิร์ฟ Fabric กำลังรันอยู่ หยุดเซิร์ฟก่อน หรือใช้ sync_mods.py --restart เพื่ออัปเดต mod"
fi

mkdir -p "$SERVER_DIR"

read -r MC_VERSION LOADER_VERSION < <(python3 - "$SCRIPT_DIR" "$MANIFEST_URL" <<'PY'
import re
import sys
sys.path.insert(0, sys.argv[1])
from sync_mods import load_manifest
manifest = load_manifest(sys.argv[2])
pattern = re.compile(r"^[0-9A-Za-z.+-]+$")
values = [manifest.get("minecraft"), manifest.get("fabricLoader")]
if not all(isinstance(v, str) and pattern.match(v) for v in values):
    raise SystemExit("manifest ไม่มีเวอร์ชัน minecraft หรือ fabricLoader ที่ถูกต้อง")
print(values[0], values[1])
PY
)
[ -n "${LOADER_VERSION:-}" ] || fail "อ่านเวอร์ชันจาก manifest ไม่สำเร็จ"

INSTALLER_VERSION="$(curl -fsSL -A "$USER_AGENT" "$INSTALLER_META" | python3 -c '
import json
import re
import sys
for entry in json.load(sys.stdin):
    version = entry.get("version")
    if entry.get("stable") is True and isinstance(version, str) and re.match(r"^[0-9A-Za-z.+-]+$", version):
        print(version)
        break
')" || fail "โหลดรายชื่อ Fabric installer ไม่สำเร็จ"
[ -n "$INSTALLER_VERSION" ] || fail "หา Fabric installer รุ่น stable ไม่เจอ"

LAUNCHER_URL="https://meta.fabricmc.net/v2/versions/loader/$MC_VERSION/$LOADER_VERSION/$INSTALLER_VERSION/server/jar"
JAR="$SERVER_DIR/fabric-server.jar"
curl -fsSL -A "$USER_AGENT" -o "$JAR.part" "$LAUNCHER_URL" || {
  rm -f "$JAR.part"
  fail "โหลด Fabric server launcher ไม่สำเร็จ"
}
python3 -c 'import sys, zipfile; sys.exit(0 if zipfile.is_zipfile(sys.argv[1]) else 1)' "$JAR.part" || {
  rm -f "$JAR.part"
  fail "ไฟล์ Fabric server launcher เสีย"
}
if [ -f "$JAR" ] && cmp -s "$JAR.part" "$JAR"; then
  rm -f "$JAR.part"
else
  mv -f "$JAR.part" "$JAR"
fi
echo "Fabric launcher: Minecraft $MC_VERSION loader $LOADER_VERSION installer $INSTALLER_VERSION"

grep -qx "eula=true" "$SERVER_DIR/eula.txt" 2>/dev/null || printf "eula=true\n" > "$SERVER_DIR/eula.txt"

if [ ! -e "$SERVER_DIR/server.properties" ]; then
  cp "$SCRIPT_DIR/templates/server.properties" "$SERVER_DIR/server.properties"
fi

for name in whitelist.json ops.json; do
  if [ ! -e "$SERVER_DIR/$name" ] && [ -f "$OLD_SERVER_DIR/$name" ]; then
    cp "$OLD_SERVER_DIR/$name" "$SERVER_DIR/$name"
  fi
done

AUTH_CONF="$SERVER_DIR/config/EasyAuth/main.conf"
AUTH_KEY_PATTERN='^[[:space:]]*premium-auto-login[[:space:]]*[=:]'
if [ -f "$AUTH_CONF" ] && grep -qE "$AUTH_KEY_PATTERN" "$AUTH_CONF"; then
  sed -i -E "s/${AUTH_KEY_PATTERN}.*/premium-auto-login=false/" "$AUTH_CONF"
else
  mkdir -p "$(dirname "$AUTH_CONF")"
  if [ -s "$AUTH_CONF" ] && [ -n "$(tail -c1 "$AUTH_CONF")" ]; then
    printf "\n" >> "$AUTH_CONF"
  fi
  printf "premium-auto-login=false\n" >> "$AUTH_CONF"
fi

python3 - "$SCRIPT_DIR" "$MANIFEST_URL" "$SERVER_DIR" <<'PY'
import sys
sys.path.insert(0, sys.argv[1])
from sync_mods import default_fetch, load_manifest, set_motd, sync
manifest = load_manifest(sys.argv[2])
result = sync(manifest, sys.argv[3], default_fetch)
set_motd(sys.argv[3], manifest["packVersion"])
print("sync mod: เพิ่ม %d ลบ %d คงเดิม %d" % (len(result["added"]), len(result["removed"]), len(result["kept"])))
PY

render_unit

BACKUP="$OLD_SERVER_DIR/minecraft.service.paper"
if [ -e "$BACKUP" ]; then
  echo "มีไฟล์สำรอง unit เดิมอยู่แล้ว: $BACKUP"
elif unit_uses_server_dir; then
  echo "unit ปัจจุบันชี้ไปที่เซิร์ฟ Fabric แล้ว ไม่สร้างไฟล์สำรองทับ" >&2
else
  cp "$UNIT_FILE" "$BACKUP"
  echo "สำรอง unit เดิมไว้ที่ $BACKUP"
fi

echo "เสร็จแล้ว: $SERVER_DIR พร้อมรัน unit ใหม่อยู่ที่ $SERVER_DIR/minecraft.service.new"
