#!/usr/bin/env bash
# 构建云桌面镜像 autoai/user-desktop:latest：
# 在 ubuntu:22.04 内编译 apps/runtime（headless）→ 放入 images/user-desktop 构建上下文 → docker build。
# 镜像更新后，网关下次 Ensure 时发现容器镜像过期会自动重建容器。
#
# 用法：
#   bash scripts/build-user-desktop.sh --local              # 在本机用本机 Docker 构建
#   DEPLOY_HOST=deploy.example.com bash scripts/build-user-desktop.sh   # 经 SSH 在远端机器上构建
#
# 镜像只留在构建它的机器上，本脚本不会推送到任何镜像仓库。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
HOST="${DEPLOY_HOST:-}"
REMOTE_DIR="${REMOTE_BUILD_DIR:-autoai-build}"
LOCAL=0
for arg in "$@"; do
  case "$arg" in
    --local) LOCAL=1 ;;
    -h|--help)
      sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *)
      echo "unknown argument: $arg (use --local, or see --help)" >&2
      exit 1
      ;;
  esac
done

if [ "$LOCAL" = 0 ] && [ -z "$HOST" ]; then
  echo "DEPLOY_HOST is required (ssh target that can build Docker images)." >&2
  echo "To build on this machine instead: bash scripts/build-user-desktop.sh --local" >&2
  exit 1
fi

if [ "$LOCAL" = 1 ]; then
  if ! command -v docker >/dev/null 2>&1; then
    echo "docker is required to build autoai/user-desktop locally, but it is not installed." >&2
    echo "Without Docker you can use 「添加本机」 to connect a machine that runs autoai-runtime." >&2
    exit 1
  fi
  if ! docker info >/dev/null 2>&1; then
    echo "docker is installed but the Docker daemon is not reachable (stopped, or this user cannot access it)." >&2
    exit 1
  fi
  arch="$(uname -m)"
  case "$arch" in
    x86_64|amd64) ;;
    *)
      echo "images/user-desktop installs x86_64 Chrome and Docker binaries; this machine is $arch." >&2
      echo "Build on an amd64 machine, or use 「添加本机」." >&2
      exit 1
      ;;
  esac

  BUILD_DIR="${LOCAL_BUILD_DIR:-$ROOT/.local-autoai/user-desktop-build}"
  mkdir -p "$BUILD_DIR/cargo-home"
  echo "==> 在本机 ubuntu:22.04 内编译 autoai-runtime（与镜像 glibc 对齐）"
  # 宿主机若 glibc 新于镜像（22.04=2.35），本机 cargo 产物进容器会报 GLIBC_2.38 not found。
  docker run --rm --network=host \
    -v "$ROOT/apps/runtime:/src" \
    -v "$BUILD_DIR/cargo-home:/cargo" \
    -e CARGO_HOME=/cargo \
    -e RUSTUP_HOME=/cargo/rustup \
    -e PATH=/cargo/bin:/usr/bin:/bin \
    -e HOST_UID="$(id -u)" \
    -e HOST_GID="$(id -g)" \
    -w /src \
    ubuntu:22.04 bash -c '
      set -euo pipefail
      export DEBIAN_FRONTEND=noninteractive PATH=/cargo/bin:$PATH
      # 容器内以 root 编译；退出时（包括编译失败）把产物还给调用者，避免之后本机 cargo 无法写入 target。
      trap "chown -R \"$HOST_UID:$HOST_GID\" /src/target /cargo 2>/dev/null || true" EXIT
      apt-get update -qq
      apt-get install -y -qq curl ca-certificates build-essential pkg-config libssl-dev \
        libx11-dev libxtst-dev libasound2-dev libpulse-dev >/dev/null
      update-ca-certificates >/dev/null 2>&1 || true
      if ! command -v rustc >/dev/null 2>&1; then
        curl -fsSL https://sh.rustup.rs | sh -s -- -y --default-toolchain stable --profile minimal
      fi
      . /cargo/env
      # 云桌面镜像内有 ALSA，打开 linux-audio 上报 audio cap
      cargo build --release --features headless,x11,linux-audio --manifest-path Cargo.toml
    '
  install -m 0755 "$ROOT/apps/runtime/target/release/autoai-runtime" "$ROOT/images/user-desktop/autoai-runtime"
  echo "==> docker build autoai/user-desktop:latest"
  docker build --network=host -t autoai/user-desktop:latest "$ROOT/images/user-desktop"
  docker images autoai/user-desktop --format "{{.Repository}}:{{.Tag}} {{.ID}} {{.CreatedSince}}"
  echo "==> 完成。镜像在本机 Docker 中，网关创建 Ubuntu 云桌面时会使用它。本脚本不会推送镜像。"
  exit 0
fi

echo "==> 同步源码到 ${HOST}:~/${REMOTE_DIR}"
# 解到 runtime.new 再 rsync 覆盖源码，留下 target（docker 编译产物属 root，rm -rf 会失败）。
# COPYFILE_DISABLE：去掉 macOS xattr，减少 Linux tar 告警。
COPYFILE_DISABLE=1 tar -C "$ROOT/apps" --exclude=runtime/target -czf - runtime |
  ssh -o BatchMode=yes "$HOST" "set -euo pipefail; mkdir -p ~/${REMOTE_DIR}; cd ~/${REMOTE_DIR}; rm -rf runtime.src; mkdir runtime.src; tar -xzf - -C runtime.src; mkdir -p runtime; rsync -a --delete --exclude target --exclude target-* runtime.src/runtime/ runtime/; rm -rf runtime.src"
COPYFILE_DISABLE=1 tar -C "$ROOT/images" -czf - user-desktop |
  ssh -o BatchMode=yes "$HOST" "set -euo pipefail; cd ~/${REMOTE_DIR}; rm -rf user-desktop; tar -xzf -"

echo "==> 在 ubuntu:22.04 内编译 autoai-runtime（与镜像 glibc 对齐）并构建镜像"
ssh -o BatchMode=yes "$HOST" bash -s -- "$REMOTE_DIR" <<'REMOTE'
set -euo pipefail
cd ~/"$1"
mkdir -p cargo-home
# 宿主机若 glibc 新于镜像（22.04=2.35），本机 cargo 产物进容器会报 GLIBC_2.38 not found。
docker run --rm --network=host \
  -v "$PWD/runtime:/src" \
  -v "$PWD/cargo-home:/cargo" \
  -e CARGO_HOME=/cargo \
  -e RUSTUP_HOME=/cargo/rustup \
  -e PATH=/cargo/bin:/usr/bin:/bin \
  -w /src \
  ubuntu:22.04 bash -c '
    set -euo pipefail
    export DEBIAN_FRONTEND=noninteractive PATH=/cargo/bin:$PATH
    apt-get update -qq
    apt-get install -y -qq curl ca-certificates build-essential pkg-config libssl-dev \
      libx11-dev libxtst-dev libasound2-dev libpulse-dev >/dev/null
    update-ca-certificates >/dev/null 2>&1 || true
    if ! command -v rustc >/dev/null 2>&1; then
      curl -fsSL https://sh.rustup.rs | sh -s -- -y --default-toolchain stable --profile minimal
    fi
    . /cargo/env
    # 云桌面镜像内有 ALSA，打开 linux-audio 上报 audio cap
    cargo build --release --features headless,x11,linux-audio --manifest-path Cargo.toml
  '
install -m 0755 runtime/target/release/autoai-runtime user-desktop/autoai-runtime
docker build --network=host -t autoai/user-desktop:latest user-desktop
docker images autoai/user-desktop --format "{{.Repository}}:{{.Tag}} {{.ID}} {{.CreatedSince}}"
REMOTE
