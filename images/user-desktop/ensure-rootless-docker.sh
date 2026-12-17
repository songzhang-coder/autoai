#!/usr/bin/env bash
# 在云桌用户命名空间内启动 rootless dockerd（不使用宿主 docker.sock）。
set -euo pipefail

export HOME="${HOME:-/home/autoai}"
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/tmp/xdg-runtime-autoai}"
mkdir -p "$XDG_RUNTIME_DIR" "$HOME/.docker" "$HOME/.local/share/docker"
chmod 700 "$XDG_RUNTIME_DIR" || true

SOCK="$XDG_RUNTIME_DIR/docker.sock"
export DOCKER_HOST="unix://$SOCK"

if [ -S "$SOCK" ] && docker info >/dev/null 2>&1; then
  exit 0
fi

# 已有进程则直接复用。
if pgrep -u "$(id -u)" -f 'dockerd' >/dev/null 2>&1; then
  for _ in $(seq 1 30); do
    [ -S "$SOCK" ] && docker info >/dev/null 2>&1 && exit 0
    sleep 0.2
  done
fi

nohup dockerd \
  --host="unix://$SOCK" \
  --iptables=false \
  --ip6tables=false \
  --storage-driver=vfs \
  >/tmp/dockerd-rootless.log 2>&1 &

for _ in $(seq 1 50); do
  if [ -S "$SOCK" ] && docker info >/dev/null 2>&1; then
    echo "rootless docker ready at $DOCKER_HOST"
    exit 0
  fi
  sleep 0.2
done

echo "rootless docker failed to start; see /tmp/dockerd-rootless.log" >&2
exit 1
