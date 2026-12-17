#!/usr/bin/env bash
# 在构建机 ubuntu:22.04 容器内编译 linux/x64 runtime（glibc 2.35），产物写到 $1/autoai-runtime-linux-x64
set -euo pipefail
OUT_DIR="${1:?out dir}"
SRC_DIR="${2:?src dir}"
mkdir -p "$OUT_DIR"
CARGO_HOME="${CARGO_HOME_HOST:-$HOME/autoai-build/cargo-home}"
mkdir -p "$CARGO_HOME"
docker run --rm --network=host \
  -v "${SRC_DIR}:/src" \
  -v "${OUT_DIR}:/out" \
  -v "${CARGO_HOME}:/cargo" \
  -e CARGO_HOME=/cargo \
  -e RUSTUP_HOME=/cargo/rustup \
  -e PATH=/cargo/bin:/usr/bin:/bin \
  -w /src \
  ubuntu:22.04 bash -c '
    set -euo pipefail
    export DEBIAN_FRONTEND=noninteractive PATH=/cargo/bin:$PATH
    apt-get update -qq
    apt-get install -y -qq curl ca-certificates build-essential pkg-config libssl-dev \
      libx11-dev libxfixes-dev libxtst-dev libxcb1-dev libdbus-1-dev libasound2-dev >/dev/null
    update-ca-certificates >/dev/null 2>&1 || true
    if ! command -v rustc >/dev/null 2>&1; then
      curl -fsSL https://sh.rustup.rs | sh -s -- -y --default-toolchain stable --profile minimal
    fi
    . /cargo/env
    cargo build --release --features headless,x11,linux-audio --manifest-path Cargo.toml
    install -m 755 target/release/autoai-runtime /out/autoai-runtime-linux-x64
    /out/autoai-runtime-linux-x64 --help >/dev/null 2>&1 || true
    ls -la /out/autoai-runtime-linux-x64
  '
