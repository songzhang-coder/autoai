#!/usr/bin/env bash
# 为本地 docker build 准备 runtime 制品：把 Release（或本地目录）里的
# autoai-runtime-<platform> 与同名 .json 放到 docker/runtime/<platform>/。
#
# 用法：
#   scripts/fetch-runtime-for-docker.sh [--version 0.2.26] [--tag v0.2.26]
#        [--repo songzhang-coder/autobot] [--platform linux-x64,linux-arm64]
#        [--from-dir /path/to/runtime-artifacts] [--dest docker/runtime]
#
# 说明：
#   - 默认从 GitHub Release 下载（公开资产，无需 token）；--from-dir 可离线/内网复制本地已下载的制品。
#   - 每个平台都必须有 .json 清单；脚本用清单里的 sha256 校验二进制，版本必须与 --version 一致。
#   - 产物目录被 docker/runtime/.gitignore 忽略，不会进 git。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REPO="songzhang-coder/autobot"
VERSION=""
TAG=""
PLATFORMS="linux-x64,linux-arm64"
FROM_DIR=""
DEST="$ROOT/docker/runtime"

while [ $# -gt 0 ]; do
  case "$1" in
    --version) VERSION="${2:-}"; shift 2 ;;
    --tag) TAG="${2:-}"; shift 2 ;;
    --repo) REPO="${2:-}"; shift 2 ;;
    --platform|--platforms) PLATFORMS="${2:-}"; shift 2 ;;
    --from-dir) FROM_DIR="${2:-}"; shift 2 ;;
    --dest) DEST="${2:-}"; shift 2 ;;
    -h|--help) sed -n '2,15p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [ -z "$VERSION" ]; then
  VERSION="$(sed -n 's/^version *= *"\([^"]*\)".*/\1/p' "$ROOT/apps/runtime/Cargo.toml" | head -1)"
fi
if [ -z "$VERSION" ]; then
  echo "--version is required (or set version in apps/runtime/Cargo.toml)" >&2
  exit 2
fi
[ -n "$TAG" ] || TAG="v${VERSION}"

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    openssl dgst -sha256 "$1" | awk '{print $NF}'
  fi
}

json_value() {
  # $1=file $2=key（只解析我们自己的扁平清单，避免依赖 jq）
  sed -n "s/.*\"$2\": *\"\\([^\"]*\\)\".*/\\1/p" "$1" | head -1
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT
BASE="https://github.com/${REPO}/releases/download/${TAG}"

mkdir -p "$DEST"
IFS=',' read -r -a PLATFORM_LIST <<< "$PLATFORMS"
fail=0
for platform in "${PLATFORM_LIST[@]}"; do
  platform="$(echo "$platform" | tr -d '[:space:]')"
  [ -n "$platform" ] || continue
  bin="autoai-runtime-${platform}"
  out_dir="${DEST}/${platform}"
  mkdir -p "$out_dir"

  if [ -n "$FROM_DIR" ]; then
    if [ ! -f "${FROM_DIR}/${bin}" ] || [ ! -f "${FROM_DIR}/${bin}.json" ]; then
      echo "FAIL  ${platform}: ${FROM_DIR} 缺少 ${bin} 或 ${bin}.json" >&2
      fail=1
      continue
    fi
    cp -f "${FROM_DIR}/${bin}" "${out_dir}/${bin}"
    cp -f "${FROM_DIR}/${bin}.json" "${out_dir}/${bin}.json"
  else
    echo "INFO  ${platform}: 下载 ${BASE}/${bin}"
    if ! curl -fsSL --retry 3 --retry-delay 2 -o "${out_dir}/${bin}" "${BASE}/${bin}"; then
      echo "FAIL  ${platform}: 无法下载 ${bin}" >&2
      fail=1
      continue
    fi
    if ! curl -fsSL --retry 3 --retry-delay 2 -o "${out_dir}/${bin}.json" "${BASE}/${bin}.json"; then
      echo "FAIL  ${platform}: 无法下载 ${bin}.json" >&2
      fail=1
      continue
    fi
  fi

  manifest="${out_dir}/${bin}.json"
  want_sha="$(json_value "$manifest" sha256)"
  manifest_version="$(json_value "$manifest" version)"
  if [ -z "$want_sha" ]; then
    echo "FAIL  ${platform}: 清单缺少 sha256" >&2
    fail=1
    continue
  fi
  if [ -n "$manifest_version" ] && [ "$manifest_version" != "$VERSION" ]; then
    echo "FAIL  ${platform}: 清单版本 ${manifest_version} != ${VERSION}" >&2
    fail=1
    continue
  fi
  got_sha="$(sha256_file "${out_dir}/${bin}")"
  if [ "$got_sha" != "$want_sha" ]; then
    echo "FAIL  ${platform}: sha256=${got_sha} 与清单 ${want_sha} 不一致" >&2
    fail=1
    continue
  fi
  chmod +x "${out_dir}/${bin}" 2>/dev/null || true
  echo "PASS  ${platform}: ${out_dir}/${bin} sha256=${got_sha} version=${manifest_version}"
done

if [ "$fail" -ne 0 ]; then
  echo "== fetch-runtime-for-docker: FAIL ==" >&2
  exit 1
fi
echo "== fetch-runtime-for-docker: OK version=${VERSION} tag=${TAG} =="
