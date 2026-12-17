#!/usr/bin/env bash
# 一次性：把品类拆分前落在 users/{uid}/ 的云桌面家目录迁入 desk-ubuntu，
# 对齐 machine-id / 设备票 / 会话绑定，并拆除旧名容器。
# 新路径只认 users/{uid}/desk-{flavor} → /home/autoai。
#
# 在部署机上需进宿主机 mount namespace 执行（解 bind / 搬目录）：
#   docker run --rm --privileged --pid=host \
#     -v /path/to/migrate-desk-ubuntu-homes.sh:/tmp/migrate.sh:ro \
#     -v /var/run/docker.sock:/var/run/docker.sock \
#     alpine nsenter -t 1 -m -u -i -n -- /bin/bash /tmp/migrate.sh
set -euo pipefail

AGENTS_ROOT="${AGENTS_ROOT:-/opt/autoai/data/.ws-agents}"
USERS_ROOT="$AGENTS_ROOT/users"
HOST_ROOT="$AGENTS_ROOT/host"
STAMP="${STAMP:-$(date +%Y%m%d%H%M%S)}"
DRY_RUN="${DRY_RUN:-0}"
PGPASSWORD="${PGPASSWORD:-c1d959014605214d22c1d87cc9b9035a}"

log() { printf '%s\n' "$*"; }
run() {
  if [ "$DRY_RUN" = 1 ]; then
    log "DRY $*"
  else
    "$@"
  fi
}

rt_from_mid() {
  python3 -c 'import hashlib,sys; print("rt-"+hashlib.sha256(sys.argv[1].encode()).hexdigest()[:16])' "$1"
}

is_desk_name() {
  case "$1" in
    desk-ubuntu|desk-kylin|desk-ubuntu.bak*|desk-kylin.bak*|legacy-root-bak*) return 0 ;;
    *) return 1 ;;
  esac
}

parent_extra_count() {
  local u="$1" n=0 e b
  shopt -s nullglob dotglob
  for e in "$u"/* "$u"/.[!.]* "$u"/..?*; do
    [ -e "$e" ] || continue
    b=$(basename "$e")
    [ "$b" = "." ] || [ "$b" = ".." ] && continue
    if is_desk_name "$b"; then
      continue
    fi
    n=$((n + 1))
  done
  shopt -u nullglob dotglob
  echo "$n"
}

desk_entry_count() {
  local d="$1"
  [ -d "$d" ] || { echo 0; return; }
  ls -A "$d" 2>/dev/null | wc -l | tr -d ' '
}

has_bind() {
  mountpoint -q "$1" 2>/dev/null
}

projectish_in_parent() {
  # 父目录里有明显项目/工作区条目（相对 desk 多出来的真数据）
  local u="$1" e b
  shopt -s nullglob
  for e in "$u"/*; do
    b=$(basename "$e")
    is_desk_name "$b" && continue
    case "$b" in
      Desktop|Downloads|autoai-plugins|bot-*) continue ;;
      .*) continue ;;
    esac
    if [ -d "$e" ] || [ -f "$e" ]; then
      shopt -u nullglob
      return 0
    fi
  done
  shopt -u nullglob
  return 1
}

stop_user_desks() {
  local id="$1" safe name
  safe=$(printf '%s' "$id" | tr -c 'A-Za-z0-9_-' '-')
  for name in "autoai-desk-$safe" "autoai-desk-ubuntu-$safe" "autoai-desk-kylin-$safe"; do
    if docker inspect "$name" >/dev/null 2>&1; then
      run docker stop -t 5 "$name" >/dev/null 2>&1 || true
      run docker rm -f "$name" >/dev/null 2>&1 || true
      log "  removed container $name"
    fi
  done
}

move_parent_into_desk() {
  local u="$1" desk="$2" e b
  run mkdir -p "$desk"
  shopt -s nullglob dotglob
  for e in "$u"/* "$u"/.[!.]* "$u"/..?*; do
    [ -e "$e" ] || continue
    b=$(basename "$e")
    [ "$b" = "." ] || [ "$b" = ".." ] && continue
    is_desk_name "$b" && continue
    run mv "$e" "$desk/"
  done
  shopt -u nullglob dotglob
}

stash_parent_leftovers() {
  local u="$1" bak="$u/legacy-root-bak-$STAMP" e b
  run mkdir -p "$bak"
  shopt -s nullglob dotglob
  for e in "$u"/* "$u"/.[!.]* "$u"/..?*; do
    [ -e "$e" ] || continue
    b=$(basename "$e")
    [ "$b" = "." ] || [ "$b" = ".." ] && continue
    is_desk_name "$b" && continue
    run mv "$e" "$bak/"
  done
  shopt -u nullglob dotglob
  # 空备份目录删掉
  if [ "$DRY_RUN" != 1 ] && [ -d "$bak" ] && [ -z "$(ls -A "$bak" 2>/dev/null || true)" ]; then
    rmdir "$bak" 2>/dev/null || true
  fi
}

align_host_device() {
  local id="$1" mid="$2" want hostdir devices terminals ubuntu_state
  want=$(rt_from_mid "$mid")
  hostdir="$HOST_ROOT/$id"
  run mkdir -p "$hostdir"
  ubuntu_state="$hostdir/linuxhost-ubuntu.json"
  devices="$hostdir/runtime-devices.json"
  terminals="$hostdir/terminals.json"

  if [ "$DRY_RUN" = 1 ]; then
    log "  DRY align device → $want (mid=${mid:0:8}…)"
    return
  fi

  printf '{\n  "deviceId": "%s"\n}\n' "$want" >"$ubuntu_state"
  rm -f "$hostdir/linuxhost-device.json"

  python3 - "$devices" "$terminals" "$want" <<'PY'
import json, sys, os, time
devices_path, terminals_path, want = sys.argv[1:4]
now = time.strftime("%Y-%m-%dT%H:%M:%S.000000Z", time.gmtime())

def load(path, default):
    if not os.path.isfile(path):
        return default
    with open(path) as f:
        return json.load(f)

dev = load(devices_path, {"devices": [], "tickets": []})
devs = [d for d in dev.get("devices") or [] if d.get("managedByPlatform")]
token = ""
label = "Ubuntu 云桌面"
if devs:
    token = (devs[0].get("token") or "").strip()
    label = (devs[0].get("label") or label).strip() or label
# keep non-platform devices/tickets
others = [d for d in dev.get("devices") or [] if not d.get("managedByPlatform")]
platform = {
    "deviceId": want,
    "token": token,
    "label": label,
    "osHint": "linux",
    "createdAt": (devs[0].get("createdAt") if devs else now),
    "managedByPlatform": True,
    "platformFlavor": "ubuntu",
}
if not platform["token"]:
    # leave tickets; Ensure will reissue when needed
    platform["token"] = ""
dev["devices"] = others + ([platform] if platform["token"] else others)
if platform["token"]:
    # replace platform row
    dev["devices"] = others + [platform]
with open(devices_path, "w") as f:
    json.dump(dev, f, indent=2)
    f.write("\n")

term = load(terminals_path, {"terminals": []})
rows = [r for r in term.get("terminals") or [] if not (
    r.get("provisionedBy") == "platform" or (r.get("platformFlavor") or "") == "ubuntu"
)]
if platform["token"] or True:
    rows.append({
        "id": want,
        "kind": "client",
        "displayName": "Ubuntu 云桌面",
        "hostname": "",
        "os": "linux",
        "workspaceRoot": "/home/autoai",
        "provisionedBy": "platform",
        "platformFlavor": "ubuntu",
        "lastSeen": now,
    })
term["terminals"] = rows
with open(terminals_path, "w") as f:
    json.dump(term, f, indent=2)
    f.write("\n")
print(want)
PY

  # 会话绑定改到 want
  docker exec -e PGPASSWORD="$PGPASSWORD" autoai-postgres psql -U autoai -d autoai -v ON_ERROR_STOP=1 -P pager=off -c "
SET search_path TO agent;
UPDATE session_overrides
SET env_json = jsonb_set(
      jsonb_set(COALESCE(env_json,'{}'::jsonb), '{WS_WORKSPACE_DEVICE}', to_jsonb('${want}'::text)),
      '{WS_WORKSPACE_DEVICE_LABEL}', to_jsonb('Ubuntu 云桌面'::text)
    )
WHERE owner_user_id='${id}'
  AND COALESCE(env_json->>'WS_WORKSPACE_DEVICE','') <> ''
  AND COALESCE(env_json->>'WS_WORKSPACE_DEVICE','') <> '${want}';
" >/dev/null || log "  warn: session_overrides update skipped"
  log "  aligned device $want"
}

migrate_one() {
  local id="$1"
  local u="$USERS_ROOT/$id"
  local desk="$u/desk-ubuntu"
  local pmid dmid extra desk_n mode

  [ -d "$u" ] || return 0
  pmid=$(cat "$u/.config/autoai/machine-id" 2>/dev/null || true)
  dmid=$(cat "$desk/.config/autoai/machine-id" 2>/dev/null || true)
  extra=$(parent_extra_count "$u")
  desk_n=$(desk_entry_count "$desk")

  mode=""
  if has_bind "$desk"; then
    mode=from_parent_bind
  elif [ "$extra" -gt 0 ] && { [ ! -d "$desk" ] || [ "$desk_n" -le 3 ]; }; then
    mode=from_parent_empty_desk
  elif [ "$extra" -gt 0 ] && [ -n "$pmid" ] && [ -n "$dmid" ] && [ "$pmid" != "$dmid" ] && projectish_in_parent "$u"; then
    mode=from_parent_richer
  elif [ "$extra" -gt 0 ]; then
    mode=stash_parent
  else
    log "SKIP $id (already desk-only)"
    # 仍把 legacy state 收到 ubuntu
    if [ -f "$HOST_ROOT/$id/linuxhost-device.json" ] && [ ! -f "$HOST_ROOT/$id/linuxhost-ubuntu.json" ]; then
      if [ "$DRY_RUN" = 1 ]; then
        log "  DRY promote legacy host state"
      else
        mv "$HOST_ROOT/$id/linuxhost-device.json" "$HOST_ROOT/$id/linuxhost-ubuntu.json"
      fi
    fi
    return 0
  fi

  log "MIGRATE $id mode=$mode extra=$extra desk_n=$desk_n pmid=${pmid:-none} dmid=${dmid:-none}"
  stop_user_desks "$id"

  if has_bind "$desk"; then
    run umount "$desk"
    log "  umount bind"
  fi

  case "$mode" in
    from_parent_bind|from_parent_empty_desk|from_parent_richer)
      if [ -d "$desk" ] && [ "$desk_n" -gt 0 ]; then
        run mv "$desk" "$u/desk-ubuntu.bak-empty-$STAMP"
        log "  bak desk → desk-ubuntu.bak-empty-$STAMP"
      fi
      run mkdir -p "$desk"
      move_parent_into_desk "$u" "$desk"
      ;;
    stash_parent)
      stash_parent_leftovers "$u"
      ;;
  esac

  dmid=$(cat "$desk/.config/autoai/machine-id" 2>/dev/null || true)
  if [ -z "$dmid" ]; then
    log "  warn: desk has no machine-id yet; leave device files for EnsureDevice"
    return 0
  fi
  align_host_device "$id" "$dmid"
}

main() {
  if [ ! -d "$USERS_ROOT" ]; then
    log "missing $USERS_ROOT"
    exit 1
  fi
  local id
  if [ "$#" -gt 0 ]; then
    for id in "$@"; do
      migrate_one "$id"
    done
  else
    for id in $(ls "$USERS_ROOT"); do
      migrate_one "$id"
    done
  fi
  log "done"
}

main "$@"
