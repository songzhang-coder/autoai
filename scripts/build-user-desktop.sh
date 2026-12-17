#!/usr/bin/env bash
# 在测试机上构建云桌面镜像 autoai/user-desktop:latest：
# 同步 apps/runtime 与 images/user-desktop → 测试机编译 autoai-runtime（headless）→ 放入构建上下文 → docker build。
# 镜像更新后，网关下次 Ensure 时发现容器镜像过期会自动重建容器。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
HOST="${DEPLOY_HOST:-}"
REMOTE_DIR="${REMOTE_BUILD_DIR:-autoai-build}"
if [ -z "$HOST" ]; then
  echo "DEPLOY_HOST is required (ssh target that can build Docker images)" >&2
  exit 1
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
