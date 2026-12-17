#!/usr/bin/env bash
# 在测试机上从银河麒麟桌面版 ISO 构建云桌面镜像 autoai/kylin-desktop:latest。
# 步骤：ISO → squashfs → docker import（autoai/kylin-rootfs:v10-sp1）
#      → 在根文件系统内编译 autoai-runtime → docker build 叠启动脚本。
#
# 用法：
#   DEPLOY_HOST=deploy.example.com \
#   KYLIN_ISO=~/Downloads/Kylin-Desktop-V10-SP1-2503-HWE-Release-20250430-X86_64.iso \
#   bash scripts/build-kylin-desktop.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
HOST="${DEPLOY_HOST:-}"
REMOTE_DIR="${REMOTE_BUILD_DIR:-autoai-build}"
ISO_SRC="${KYLIN_ISO:-$HOME/Downloads/Kylin-Desktop-V10-SP1-2503-HWE-Release-20250430-X86_64.iso}"
ISO_NAME="$(basename "$ISO_SRC")"
ROOTFS_IMAGE="${KYLIN_ROOTFS_IMAGE:-autoai/kylin-rootfs:v10-sp1}"
DESKTOP_IMAGE="${KYLIN_DESKTOP_IMAGE:-autoai/kylin-desktop:latest}"

if [ -z "$HOST" ]; then
  echo "DEPLOY_HOST is required (ssh target that can build Docker images)" >&2
  exit 1
fi
if [ ! -f "$ISO_SRC" ]; then
  echo "KYLIN_ISO not found: $ISO_SRC" >&2
  exit 1
fi

echo "==> 同步 ISO 到 ${HOST}:~/${REMOTE_DIR}/kylin-iso/"
ssh -o BatchMode=yes "$HOST" "mkdir -p ~/${REMOTE_DIR}/kylin-iso ~/${REMOTE_DIR}/kylin-work"
rsync -aP "$ISO_SRC" "${HOST}:~/${REMOTE_DIR}/kylin-iso/${ISO_NAME}"

echo "==> 同步 runtime 源码与 kylin-desktop 构建上下文"
COPYFILE_DISABLE=1 tar -C "$ROOT/apps" --exclude=runtime/target -czf - runtime |
  ssh -o BatchMode=yes "$HOST" "set -euo pipefail; mkdir -p ~/${REMOTE_DIR}; cd ~/${REMOTE_DIR}; rm -rf runtime.src; mkdir runtime.src; tar -xzf - -C runtime.src; mkdir -p runtime; rsync -a --delete --exclude target --exclude target-* runtime.src/runtime/ runtime/; rm -rf runtime.src"
COPYFILE_DISABLE=1 tar -C "$ROOT/images" -czf - kylin-desktop |
  ssh -o BatchMode=yes "$HOST" "set -euo pipefail; cd ~/${REMOTE_DIR}; rm -rf kylin-desktop; tar -xzf -"

echo "==> 在 ${HOST} 上：导入 rootfs + 编译 runtime + 构建桌面镜像"
ssh -o BatchMode=yes "$HOST" bash -s -- "$REMOTE_DIR" "$ISO_NAME" "$ROOTFS_IMAGE" "$DESKTOP_IMAGE" <<'REMOTE'
set -euo pipefail
REMOTE_DIR="$1"
ISO_NAME="$2"
ROOTFS_IMAGE="$3"
DESKTOP_IMAGE="$4"
cd ~/"$REMOTE_DIR"
ISO_PATH="$PWD/kylin-iso/$ISO_NAME"
WORK="$PWD/kylin-work"
mkdir -p "$WORK" cargo-home

if ! docker image inspect "$ROOTFS_IMAGE" >/dev/null 2>&1; then
  echo "==> 从 squashfs 导入 $ROOTFS_IMAGE（首次较久；全程在特权容器内，避免宿主机权限问题）"
  # 上次失败可能留下 root 属主目录，用特权容器清掉。
  if [ -e "$WORK/rootfs" ]; then
    docker run --rm -v "$WORK:/work" ubuntu:22.04 rm -rf /work/rootfs
  fi
  docker run --rm --privileged \
    -v "$ISO_PATH:/iso.iso:ro" \
    -v /var/run/docker.sock:/var/run/docker.sock \
    -v /usr/bin/docker:/usr/bin/docker:ro \
    -e ROOTFS_IMAGE="$ROOTFS_IMAGE" \
    ubuntu:22.04 bash -c '
      set -euo pipefail
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq
      apt-get install -y -qq squashfs-tools >/dev/null
      mkdir -p /mnt/iso /rootfs
      mount -o loop,ro /iso.iso /mnt/iso
      echo "squashfs=$(du -h /mnt/iso/casper/filesystem.squashfs | awk "{print \$1}")"
      unsquashfs -f -d /rootfs /mnt/iso/casper/filesystem.squashfs
      umount /mnt/iso
      rm -rf /rootfs/var/cache/apt/archives/* /rootfs/tmp/* /rootfs/var/tmp/* 2>/dev/null || true
      tar -C /rootfs -cf - . | docker import \
        -c "ENV DEBIAN_FRONTEND=noninteractive" \
        -c "CMD [\"/bin/bash\"]" \
        - "$ROOTFS_IMAGE"
      rm -rf /rootfs
    '
  echo "==> 已导入 $ROOTFS_IMAGE"
else
  echo "==> 复用已有 $ROOTFS_IMAGE"
fi

echo "==> 在 ubuntu:20.04 编译 autoai-runtime（与麒麟 glibc 2.31 对齐；ISO 自带软件源在构建环境里不可用）"
# 独立 target 目录，避免与 user-desktop（ubuntu:22.04）互相踩。
mkdir -p runtime-target-focal
docker run --rm --network=host \
  -v "$PWD/runtime:/src" \
  -v "$PWD/runtime-target-focal:/target" \
  -v "$PWD/cargo-home-focal:/cargo" \
  -e CARGO_HOME=/cargo \
  -e RUSTUP_HOME=/cargo/rustup \
  -e CARGO_TARGET_DIR=/target \
  -e PATH=/cargo/bin:/usr/bin:/bin \
  -w /src \
  ubuntu:20.04 bash -c '
    set -euo pipefail
    export DEBIAN_FRONTEND=noninteractive PATH=/cargo/bin:$PATH
    apt-get update -qq
    apt-get install -y -qq curl ca-certificates build-essential pkg-config libssl-dev \
      libx11-dev libxtst-dev libasound2-dev libpulse-dev >/dev/null
    update-ca-certificates >/dev/null 2>&1 || true
    if [ ! -x /cargo/bin/rustc ]; then
      curl -fsSL https://sh.rustup.rs | sh -s -- -y --default-toolchain stable --profile minimal
    fi
    # shellcheck disable=SC1091
    . /cargo/env
    rustup default stable
    rustc --version
    cargo build --release --features headless,x11,linux-audio --manifest-path Cargo.toml
  '
install -m 0755 runtime-target-focal/release/autoai-runtime kylin-desktop/autoai-runtime

echo "==> docker build $DESKTOP_IMAGE"
docker build --network=host -t "$DESKTOP_IMAGE" kylin-desktop
docker images "$DESKTOP_IMAGE" --format "{{.Repository}}:{{.Tag}} {{.ID}} {{.CreatedSince}} {{.Size}}"
REMOTE

echo "==> 完成：$DESKTOP_IMAGE @ $HOST"
