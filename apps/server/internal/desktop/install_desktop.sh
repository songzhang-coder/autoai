#!/bin/sh
# 用户侧 Linux runtime 按需桌面。
# 通用 Linux：对齐 images/user-desktop（Xvfb + XFCE）。
# 银河麒麟：用宿主 ukui-session（缺则 apt 装），写 UKUI start-session；Xvfb 可从 user-desktop 播种。
# 网关只对 provisionedBy=user 的 Linux+desktop 下发；心跳 RunOnSync 后无 rc2 时自动 ensure。
# 改本脚本必须升 DesktopInstallPayloadVersion。
set -eu
PREFIX="${HOME}/.autoai/desktop"
DESKTOP_IMAGE="${AUTOAI_DESKTOP_IMAGE:-autoai/user-desktop:latest}"
KYLIN_APT_MIRROR="${AUTOAI_KYLIN_APT_MIRROR:-http://archive.kylinos.cn/kylin/KYLIN-ALL}"
mkdir -p "$PREFIX"
is_kylin() {
  [ -r /etc/os-release ] || return 1
  grep -qiE '^ID=["'\'']?kylin["'\'']?$' /etc/os-release
}
lib_multiarch() {
  case "$(uname -m)" in
    aarch64|arm64) printf '%s\n' aarch64-linux-gnu ;;
    *) printf '%s\n' x86_64-linux-gnu ;;
  esac
}
host_arch() {
  case "$(uname -m)" in
    aarch64|arm64) printf '%s\n' arm64 ;;
    x86_64|amd64) printf '%s\n' amd64 ;;
    *) printf '%s\n' "$(uname -m)" ;;
  esac
}
chrome_deb_arch() {
  case "$(uname -m)" in
    aarch64|arm64) printf '%s\n' arm64 ;;
    x86_64|amd64) printf '%s\n' amd64 ;;
    *)
      echo "当前架构 $(uname -m) 无 Google Chrome deb" >&2
      return 1
      ;;
  esac
}
extract_debs() {
  command -v apt-get >/dev/null 2>&1
  command -v dpkg-deb >/dev/null 2>&1
  [ "$#" -gt 0 ] || return 0
  mkdir -p "$PREFIX"
  tmp="$(mktemp -d)"
  export DEBIAN_FRONTEND=noninteractive
  # 子 shell 内 cd，避免 tmp 删除后父 shell cwd 失效。
  if ! (
    cd "$tmp"
    apt-get update -qq >/dev/null 2>&1 || true
    apt-get download "$@" >/dev/null 2>&1
  ); then
    rm -rf "$tmp"
    echo "apt-get download 未完全成功: $*" >&2
    return 1
  fi
  for deb in "$tmp"/*.deb; do
    [ -f "$deb" ] || continue
    dpkg-deb -x "$deb" "$PREFIX"
  done
  rm -rf "$tmp"
}
# 递归 Depends 包名。传递依赖跳过宿主已装以控制体积；种子包由 ensure_prefix_bins 强制解压进 PREFIX。
recurse_debs() {
  apt-cache depends --recurse --no-recommends --no-suggests --no-conflicts --no-breaks --no-replaces --no-enhances \
    "$@" \
    | awk '/^[[:alnum:]]/{print $1}' | sort -u | while read -r pkg; do
    case "$pkg" in
      *:*) continue ;;
    esac
    if dpkg-query -W -f='${Status}' "$pkg" 2>/dev/null | grep -q 'ok installed'; then
      continue
    fi
    printf '%s\n' "$pkg"
  done
}
xfce_debs() {
  recurse_debs xfce4 xfce4-terminal dbus-x11 exo-utils fonts-noto-cjk
}
# Greybird GTK + elementary-xfce 图标：观感包无独立二进制，按主题文件是否进 PREFIX 判定。
ensure_desktop_themes() {
  if [ -f "${PREFIX}/usr/share/icons/elementary-xfce-dark/index.theme" ] \
    && [ -d "${PREFIX}/usr/share/themes/Greybird" ]; then
    return 0
  fi
  command -v apt-get >/dev/null 2>&1 || return 1
  command -v dpkg-deb >/dev/null 2>&1 || return 1
  extract_debs greybird-gtk-theme elementary-xfce-icon-theme gtk2-engines-murrine || true
  # shellcheck disable=SC2046
  debs="$(recurse_debs greybird-gtk-theme elementary-xfce-icon-theme gtk2-engines-murrine)"
  if [ -n "$debs" ]; then
    # shellcheck disable=SC2086
    extract_debs $debs || true
  fi
  [ -f "${PREFIX}/usr/share/icons/elementary-xfce-dark/index.theme" ] || {
    echo "缺少 elementary-xfce-dark 图标主题" >&2
    return 1
  }
  [ -d "${PREFIX}/usr/share/themes/Greybird" ] || {
    echo "缺少 Greybird GTK 主题" >&2
    return 1
  }
}
chrome_dep_debs() {
  deb="$1"
  {
    dpkg-deb -f "$deb" Pre-Depends 2>/dev/null || true
    dpkg-deb -f "$deb" Depends 2>/dev/null || true
  } | tr ',' '\n' | while read -r item; do
    item="$(printf '%s' "$item" | sed -E 's/^[[:space:]]+//; s/[[:space:]]+$//')"
    [ -n "$item" ] || continue
    # 取 | 前第一个候选，去掉版本约束。
    pkg="$(printf '%s' "$item" | awk -F'|' '{print $1}' | sed -E 's/\([^)]*\)//g; s/^[[:space:]]+//; s/[[:space:]]+$//; s/:any$//')"
    case "$pkg" in
      ''|*:*) continue ;;
    esac
    printf '%s\n' "$pkg"
  done | sort -u
}
prefix_has_bin() {
  bin="$1"
  [ -x "${PREFIX}/usr/bin/${bin}" ] || [ -x "${PREFIX}/bin/${bin}" ] || [ -x "${PREFIX}/usr/sbin/${bin}" ]
}
host_has_bin() {
  bin="$1"
  [ -x "/usr/bin/${bin}" ] || [ -x "/bin/${bin}" ] || [ -x "/usr/sbin/${bin}" ]
}
# PREFIX 或宿主任一具备即可（云桌面/打包机已有系统包时不强制再 download）。
have_bin() {
  prefix_has_bin "$1" || host_has_bin "$1"
}
# 用法: ensure_prefix_bins bin1 [bin2...] -- pkg-a [pkg-b...]
ensure_prefix_bins() {
  bins=""
  pkgs=""
  mode=bins
  for arg in "$@"; do
    if [ "$arg" = "--" ]; then
      mode=pkgs
      continue
    fi
    if [ "$mode" = bins ]; then
      bins="${bins} ${arg}"
    else
      pkgs="${pkgs} ${arg}"
    fi
  done
  need=0
  for bin in $bins; do
    if ! have_bin "$bin"; then
      need=1
      break
    fi
  done
  [ "$need" = 1 ] || return 0
  command -v apt-get >/dev/null 2>&1 || return 1
  command -v dpkg-deb >/dev/null 2>&1 || return 1
  # shellcheck disable=SC2086
  extract_debs $pkgs || true
  # shellcheck disable=SC2086
  debs="$(recurse_debs $pkgs)"
  if [ -n "$debs" ]; then
    # shellcheck disable=SC2086
    extract_debs $debs || true
  fi
  for bin in $bins; do
    if have_bin "$bin"; then
      continue
    fi
    echo "缺少 ${bin}（PREFIX 与宿主皆无）" >&2
    return 1
  done
}
system_chrome_bin() {
  for cand in google-chrome-stable google-chrome chromium-browser chromium; do
    if command -v "$cand" >/dev/null 2>&1; then
      command -v "$cand"
      return 0
    fi
  done
  if [ -x /opt/google/chrome/google-chrome ]; then
    printf '%s\n' /opt/google/chrome/google-chrome
    return 0
  fi
  return 1
}
install_chrome() {
  if [ -x "${PREFIX}/opt/google/chrome/google-chrome" ]; then
    return 0
  fi
  if system_chrome_bin >/dev/null 2>&1; then
    return 0
  fi
  command -v apt-get >/dev/null 2>&1
  command -v dpkg-deb >/dev/null 2>&1
  arch="$(chrome_deb_arch)"
  tmp="$(mktemp -d)"
  url="https://dl.google.com/linux/direct/google-chrome-stable_current_${arch}.deb"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "${tmp}/chrome.deb" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "${tmp}/chrome.deb" "$url"
  else
    rm -rf "$tmp"
    echo "需要 curl 或 wget 以下载 Chrome" >&2
    return 1
  fi
  mkdir -p "$PREFIX"
  dpkg-deb -x "${tmp}/chrome.deb" "$PREFIX"
  deps="$(chrome_dep_debs "${tmp}/chrome.deb")"
  rm -rf "$tmp"
  if [ -n "$deps" ]; then
    # shellcheck disable=SC2086
    if ! extract_debs $deps; then
      echo "Chrome 依赖解压未完全成功，将依赖系统已有库" >&2
    fi
  fi
  test -x "${PREFIX}/opt/google/chrome/google-chrome"
}
write_chrome_wrapper() {
  mkdir -p "${HOME}/.local/bin"
  libarch="$(lib_multiarch)"
  cat > "${HOME}/.local/bin/autoai-chrome" <<EOF
#!/bin/sh
PREFIX="\${HOME}/.autoai/desktop"
LIBARCH="${libarch}"
export LD_LIBRARY_PATH="\${PREFIX}/usr/lib/\${LIBARCH}:\${PREFIX}/usr/lib:\${PREFIX}/opt/google/chrome:\${LD_LIBRARY_PATH:-}"
BIN=""
if [ -x /opt/google/chrome/google-chrome ]; then
  BIN=/opt/google/chrome/google-chrome
elif [ -x "\${PREFIX}/opt/google/chrome/google-chrome" ]; then
  BIN="\${PREFIX}/opt/google/chrome/google-chrome"
elif command -v google-chrome-stable >/dev/null 2>&1; then
  BIN="\$(command -v google-chrome-stable)"
elif command -v google-chrome >/dev/null 2>&1; then
  BIN="\$(command -v google-chrome)"
elif command -v chromium-browser >/dev/null 2>&1; then
  BIN="\$(command -v chromium-browser)"
elif command -v chromium >/dev/null 2>&1; then
  BIN="\$(command -v chromium)"
else
  echo "未找到 Chrome/Chromium" >&2
  exit 1
fi
exec "\$BIN" \\
  --no-sandbox \\
  --disable-dev-shm-usage \\
  --no-first-run \\
  --disable-fre \\
  --no-default-browser-check \\
  --remote-debugging-port=9222 \\
  --remote-allow-origins='*' \\
  --user-data-dir="\${HOME}/.chrome-profile" \\
  "\$@"
EOF
  chmod +x "${HOME}/.local/bin/autoai-chrome"
}
install_input_tools() {
  ensure_prefix_bins xclip xdotool -- xclip xdotool
}
write_prefix_tool_wrappers() {
  mkdir -p "${HOME}/.local/bin"
  libarch="$(lib_multiarch)"
  for tool in xclip xdotool scrot convert socat git jq curl wget ssh; do
    cat > "${HOME}/.local/bin/${tool}" <<EOF
#!/bin/sh
PREFIX="\${HOME}/.autoai/desktop"
LIBARCH="${libarch}"
export LD_LIBRARY_PATH="\${PREFIX}/usr/lib/\${LIBARCH}:\${PREFIX}/usr/lib:\${LD_LIBRARY_PATH:-}"
if [ -x "\${PREFIX}/usr/bin/${tool}" ]; then
  exec "\${PREFIX}/usr/bin/${tool}" "\$@"
fi
if [ -x "\${PREFIX}/bin/${tool}" ]; then
  exec "\${PREFIX}/bin/${tool}" "\$@"
fi
if [ -x "/usr/bin/${tool}" ]; then
  exec "/usr/bin/${tool}" "\$@"
fi
if [ -x "/bin/${tool}" ]; then
  exec "/bin/${tool}" "\$@"
fi
echo "${tool}: 未找到可执行文件" >&2
exit 1
EOF
    chmod +x "${HOME}/.local/bin/${tool}"
  done
}
download_to() {
  dest="$1"
  url="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$dest" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$dest" "$url"
  elif [ -x "${HOME}/.local/bin/curl" ]; then
    "${HOME}/.local/bin/curl" -fsSL -o "$dest" "$url"
  elif [ -x "${PREFIX}/usr/bin/curl" ]; then
    "${PREFIX}/usr/bin/curl" -fsSL -o "$dest" "$url"
  else
    echo "需要 curl 或 wget" >&2
    return 1
  fi
}
install_bun() {
  mkdir -p "${HOME}/.local/bin"
  if [ -x "${HOME}/.local/bin/bun" ]; then
    return 0
  fi
  arch="$(host_arch)"
  case "$arch" in
    arm64) zipname=bun-linux-aarch64.zip ;;
    amd64) zipname=bun-linux-x64.zip ;;
    *)
      echo "当前架构无 Bun 制品" >&2
      return 1
      ;;
  esac
  tmp="$(mktemp -d)"
  if ! download_to "${tmp}/bun.zip" "https://github.com/oven-sh/bun/releases/latest/download/${zipname}"; then
    rm -rf "$tmp"
    return 1
  fi
  if command -v python3 >/dev/null 2>&1; then
    python3 -m zipfile -e "${tmp}/bun.zip" "${tmp}/bun"
  elif [ -x "${PREFIX}/usr/bin/python3" ]; then
    "${PREFIX}/usr/bin/python3" -m zipfile -e "${tmp}/bun.zip" "${tmp}/bun"
  else
    rm -rf "$tmp"
    echo "需要 python3 解压 Bun" >&2
    return 1
  fi
  bunbin="$(find "${tmp}/bun" -type f -name bun | head -n1)"
  if [ -z "$bunbin" ] || [ ! -f "$bunbin" ]; then
    rm -rf "$tmp"
    echo "Bun zip 中未找到 bun" >&2
    return 1
  fi
  install -m 0755 "$bunbin" "${HOME}/.local/bin/bun"
  ln -sfn "${HOME}/.local/bin/bun" "${HOME}/.local/bin/bunx"
  rm -rf "$tmp"
  test -x "${HOME}/.local/bin/bun"
}
install_docker_cli() {
  mkdir -p "${HOME}/.local/bin" "${HOME}/.local/lib/docker/cli-plugins"
  if [ -x "${HOME}/.local/bin/docker" ] \
    && [ -x "${HOME}/.local/lib/docker/cli-plugins/docker-buildx" ] \
    && [ -x "${HOME}/.local/lib/docker/cli-plugins/docker-compose" ]; then
    return 0
  fi
  arch="$(host_arch)"
  case "$arch" in
    arm64) dock_arch=aarch64 ;;
    amd64) dock_arch=x86_64 ;;
    *)
      echo "当前架构无 Docker 静态 CLI" >&2
      return 1
      ;;
  esac
  tmp="$(mktemp -d)"
  if ! download_to "${tmp}/docker.tgz" "https://download.docker.com/linux/static/stable/${dock_arch}/docker-26.1.3.tgz"; then
    rm -rf "$tmp"
    return 1
  fi
  tar -xz -C "$tmp" -f "${tmp}/docker.tgz" docker/docker
  install -m 0755 "${tmp}/docker/docker" "${HOME}/.local/bin/docker"
  rm -rf "$tmp"
  case "$arch" in
    arm64)
      bx_url="https://github.com/docker/buildx/releases/download/v0.17.1/buildx-v0.17.1.linux-arm64"
      dc_url="https://github.com/docker/compose/releases/download/v2.29.7/docker-compose-linux-aarch64"
      ;;
    *)
      bx_url="https://github.com/docker/buildx/releases/download/v0.17.1/buildx-v0.17.1.linux-amd64"
      dc_url="https://github.com/docker/compose/releases/download/v2.29.7/docker-compose-linux-x86_64"
      ;;
  esac
  download_to "${HOME}/.local/lib/docker/cli-plugins/docker-buildx" "$bx_url"
  download_to "${HOME}/.local/lib/docker/cli-plugins/docker-compose" "$dc_url"
  chmod 0755 "${HOME}/.local/lib/docker/cli-plugins/docker-buildx" "${HOME}/.local/lib/docker/cli-plugins/docker-compose"
  # 与官方 CLI 插件发现路径对齐：~/.docker/cli-plugins
  mkdir -p "${HOME}/.docker/cli-plugins"
  ln -sfn "${HOME}/.local/lib/docker/cli-plugins/docker-buildx" "${HOME}/.docker/cli-plugins/docker-buildx"
  ln -sfn "${HOME}/.local/lib/docker/cli-plugins/docker-compose" "${HOME}/.docker/cli-plugins/docker-compose"
  test -x "${HOME}/.local/bin/docker"
}
install_fcitx() {
  ensure_prefix_bins fcitx5 -- fcitx5 fcitx5-chinese-addons fcitx5-frontend-gtk3 fcitx5-frontend-gtk4
}
install_a11y() {
  if prefix_has_bin python3 \
    && [ -d "${PREFIX}/usr/lib/python3/dist-packages/gi" ] \
    && [ -f "${PREFIX}/usr/lib/girepository-1.0/Atspi-2.0.typelib" ]; then
    return 0
  fi
  command -v apt-get >/dev/null 2>&1 || return 1
  command -v dpkg-deb >/dev/null 2>&1 || return 1
  seeds="python3 python3-gi gir1.2-atspi-2.0 libgirepository-1.0-1 gir1.2-glib-2.0 libatspi2.0-0 at-spi2-core libatk-adaptor"
  # shellcheck disable=SC2086
  extract_debs $seeds || return 1
  # shellcheck disable=SC2086
  debs="$(recurse_debs $seeds)"
  if [ -n "$debs" ]; then
    # shellcheck disable=SC2086
    extract_debs $debs || true
  fi
  test -x "${PREFIX}/usr/bin/python3"
  test -f "${PREFIX}/usr/lib/girepository-1.0/Atspi-2.0.typelib"
}
install_screenshot_tools() {
  ensure_prefix_bins scrot -- scrot imagemagick
  # convert 由 update-alternatives 在 postinst 生成；解压后补 symlink。
  if [ ! -x "${PREFIX}/usr/bin/convert" ]; then
    for cand in convert-im6.q16 convert-im6 convert-im7.q16 convert-im7; do
      if [ -x "${PREFIX}/usr/bin/${cand}" ]; then
        ln -sfn "$cand" "${PREFIX}/usr/bin/convert"
        break
      fi
    done
  fi
  prefix_has_bin convert
}
install_base_cli() {
  ensure_prefix_bins git jq curl wget ssh -- git openssh-client jq curl wget ca-certificates
}
install_socat() {
  ensure_prefix_bins socat -- socat
}
install_x11_utils() {
  ensure_prefix_bins xdpyinfo -- x11-xserver-utils
}
install_locale_pack() {
  if [ -d "${PREFIX}/usr/share/locale-langpack/zh_CN" ] || [ -d "${PREFIX}/usr/share/locale/zh_CN" ]; then
    return 0
  fi
  command -v apt-get >/dev/null 2>&1 || return 0
  command -v dpkg-deb >/dev/null 2>&1 || return 0
  extract_debs language-pack-zh-hans locales 2>/dev/null || echo "语言包解压未完全成功，将使用宿主 locale" >&2
}
# 虚拟声卡依赖 Pulse（Linux 通式）。优先宿主包；可 sudo 时 apt 装一次；否则解压进 PREFIX 供 ensure 使用。
install_pulse_audio() {
  if host_has_bin pulseaudio && host_has_bin pactl; then
    return 0
  fi
  if command -v apt-get >/dev/null 2>&1; then
    if [ -r "${HOME}/.autoai/secrets/SUDO_PASSWORD" ] && command -v sudo >/dev/null 2>&1; then
      if sudo -S -p '' apt-get update -qq <"${HOME}/.autoai/secrets/SUDO_PASSWORD" \
        && sudo -S -p '' apt-get install -y -qq pulseaudio pulseaudio-utils alsa-utils acl <"${HOME}/.autoai/secrets/SUDO_PASSWORD"; then
        host_has_bin pulseaudio && host_has_bin pactl && return 0
      fi
    elif sudo -n true 2>/dev/null; then
      sudo -n apt-get update -qq || true
      sudo -n apt-get install -y -qq pulseaudio pulseaudio-utils alsa-utils acl || true
      host_has_bin pulseaudio && host_has_bin pactl && return 0
    fi
  fi
  command -v apt-get >/dev/null 2>&1 || return 0
  command -v dpkg-deb >/dev/null 2>&1 || return 0
  seeds="pulseaudio pulseaudio-utils alsa-utils"
  # shellcheck disable=SC2086
  extract_debs $seeds || echo "PulseAudio 解压未完全成功" >&2
  # shellcheck disable=SC2086
  debs="$(recurse_debs $seeds)"
  if [ -n "$debs" ]; then
    # shellcheck disable=SC2086
    extract_debs $debs || true
  fi
  have_bin pulseaudio && have_bin pactl
}
write_autoai_audio_ensure() {
  mkdir -p "${PREFIX}/bin" "${HOME}/.local/bin"
  cat > "${PREFIX}/bin/ensure-autoai-audio" <<'AUDIO'
#!/bin/sh
# 用户级虚拟声卡：AutoAI Speaker（会议播放 / runtime 采集）+ AutoAI Mic（runtime 播放 / 会议采集）。
# 优先 snd-aloop 硬件环回（会议等 ALSA 客户端能枚举）；Pulse 挂到这对卡。
set -eu
uid="$(id -u)"
user="$(id -un)"
PREFIX="${HOME}/.autoai/desktop"
case "$(uname -m)" in
  aarch64|arm64) LIBARCH=aarch64-linux-gnu ;;
  *) LIBARCH=x86_64-linux-gnu ;;
esac
export PATH="${PREFIX}/usr/bin:${PREFIX}/bin:${PATH:-/usr/bin:/bin}"
export LD_LIBRARY_PATH="${PREFIX}/usr/lib/${LIBARCH}/pulseaudio:${PREFIX}/usr/lib/${LIBARCH}:${PREFIX}/usr/lib:${LD_LIBRARY_PATH:-}"
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/${uid}}"
mkdir -p "${XDG_RUNTIME_DIR}/pulse" "${HOME}/.config/pulse" 2>/dev/null || true
if [ ! -f "${HOME}/.asoundrc" ] || ! grep -q 'type pulse' "${HOME}/.asoundrc" 2>/dev/null; then
  cat > "${HOME}/.asoundrc" <<'ASOUND'
pcm.!default { type pulse }
ctl.!default { type pulse }
ASOUND
fi
PACTL="$(command -v pactl 2>/dev/null || true)"
PULSEBIN="$(command -v pulseaudio 2>/dev/null || true)"
if [ -z "$PACTL" ] || [ -z "$PULSEBIN" ]; then
  echo "ensure-autoai-audio: 无 pulseaudio/pactl，跳过" >&2
  exit 0
fi

sudo_bash() {
  # stdin 只给 sudo -S 读密码；脚本本身写在 -c 参数里，不读 stdin。
  if [ -r "${HOME}/.autoai/secrets/SUDO_PASSWORD" ] && command -v sudo >/dev/null 2>&1; then
    sudo -S -p '' bash -c "$1" <"${HOME}/.autoai/secrets/SUDO_PASSWORD" >/dev/null 2>&1
    return $?
  fi
  if command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
    sudo -n bash -c "$1" >/dev/null 2>&1
    return $?
  fi
  return 1
}

ensure_aloop() {
  if [ -r /proc/asound/cards ] && grep -q AutoAIMic /proc/asound/cards 2>/dev/null \
    && grep -q AutoAISpeaker /proc/asound/cards 2>/dev/null; then
    :
  else
    sudo_bash 'cat > /etc/modules-load.d/autoai-aloop.conf <<EOF
snd-aloop
EOF
cat > /etc/modprobe.d/autoai-aloop.conf <<EOF
options snd-aloop enable=1,1 index=0,1 id=AutoAISpeaker,AutoAIMic
EOF
cat > /etc/udev/rules.d/99-autoai-snd.rules <<EOF
KERNEL=="controlC*", GROUP="audio", MODE="0660"
KERNEL=="pcmC*D*[cp]", GROUP="audio", MODE="0660"
KERNEL=="timer", GROUP="audio", MODE="0660"
KERNEL=="seq", GROUP="audio", MODE="0660"
EOF
modprobe -r snd-aloop 2>/dev/null || true
modprobe snd-aloop enable=1,1 index=0,1 id=AutoAISpeaker,AutoAIMic' || true
  fi
  if [ ! -r /proc/asound/cards ]; then
    return 1
  fi
  grep -qE 'AutoAI|Loopback' /proc/asound/cards 2>/dev/null || return 1
  sudo_bash "usermod -aG audio '${user}'; chgrp audio /dev/snd/* 2>/dev/null || true; chmod 660 /dev/snd/* 2>/dev/null || true; command -v setfacl >/dev/null && setfacl -m u:${user}:rw /dev/snd/* 2>/dev/null || true" || true
  return 0
}

PA_FILE="${HOME}/.config/pulse/autoai.pa"
write_pa_null() {
  cat > "${PA_FILE}" <<'PA'
load-module module-native-protocol-unix
load-module module-null-sink sink_name=autoai_speaker sink_properties="device.description='AutoAI Speaker'"
load-module module-null-sink sink_name=autoai_mic sink_properties="device.description='AutoAI Mic'"
load-module module-remap-source master=autoai_mic.monitor source_name=autoai_mic_source source_properties="device.description='AutoAI Mic'"
set-default-sink autoai_speaker
set-default-source autoai_mic_source
PA
}

write_pa_aloop() {
  # Speaker：会议播放 hw:AutoAISpeaker,0 → runtime 采集 hw:AutoAISpeaker,1
  # Mic：runtime 播放 hw:AutoAIMic,0 → 会议采集 hw:AutoAIMic,1
  cat > "${PA_FILE}" <<'PA'
load-module module-native-protocol-unix
load-module module-alsa-sink device=hw:AutoAISpeaker,0 sink_name=autoai_speaker sink_properties="device.description='AutoAI Speaker'"
load-module module-alsa-source device=hw:AutoAISpeaker,1 source_name=autoai_speaker_cap source_properties="device.description='AutoAI Speaker'"
load-module module-alsa-sink device=hw:AutoAIMic,0 sink_name=autoai_mic sink_properties="device.description='AutoAI Mic'"
load-module module-alsa-source device=hw:AutoAIMic,1 source_name=autoai_mic_source source_properties="device.description='AutoAI Mic'"
set-default-sink autoai_speaker
set-default-source autoai_mic_source
PA
}

devices_ready() {
  "$PACTL" list short sinks 2>/dev/null | grep -q autoai_speaker \
    && "$PACTL" list short sinks 2>/dev/null | grep -q autoai_mic \
    && "$PACTL" list short sources 2>/dev/null | grep -q autoai_mic_source
}

wait_pulse() {
  i=0
  while [ "$i" -lt 40 ]; do
    "$PACTL" info >/dev/null 2>&1 && return 0
    i=$((i + 1))
    sleep 0.1
  done
  return 1
}

start_pulse_from_pa() {
  "$PULSEBIN" -nF "${PA_FILE}" --daemonize=true --exit-idle-time=-1 >/tmp/autoai-pulse.log 2>&1
}

HAS_ALOOP=0
if ensure_aloop; then
  HAS_ALOOP=1
  write_pa_aloop
else
  write_pa_null
fi

if ! "$PACTL" info >/dev/null 2>&1; then
  "$PULSEBIN" --check 2>/dev/null || true
  if [ "$HAS_ALOOP" -eq 1 ]; then
    start_pulse_from_pa || true
  else
    "$PULSEBIN" --start --exit-idle-time=-1 >/tmp/autoai-pulse.log 2>&1 \
      || "$PULSEBIN" -D --exit-idle-time=-1 >/tmp/autoai-pulse.log 2>&1 \
      || start_pulse_from_pa || true
  fi
  wait_pulse || true
fi

if ! "$PACTL" info >/dev/null 2>&1; then
  start_pulse_from_pa || true
  wait_pulse || true
fi

if ! "$PACTL" info >/dev/null 2>&1; then
  echo "ensure-autoai-audio: Pulse 未就绪" >&2
  exit 0
fi

if ! devices_ready; then
  pkill -u "${uid}" -x pulseaudio 2>/dev/null || true
  sleep 0.5
  start_pulse_from_pa || true
  wait_pulse || true
fi

if devices_ready; then
  "$PACTL" set-default-sink autoai_speaker >/dev/null 2>&1 || true
  "$PACTL" set-default-source autoai_mic_source >/dev/null 2>&1 || true
  if [ "$HAS_ALOOP" -eq 1 ]; then
    echo "ensure-autoai-audio: AutoAI Speaker + AutoAI Mic ready (alsa loopback)"
  else
    echo "ensure-autoai-audio: AutoAI Speaker + AutoAI Mic ready (pulse null-sink)"
  fi
  exit 0
fi
echo "ensure-autoai-audio: 未能创建 AutoAI 设备" >&2
exit 0
AUDIO
  chmod +x "${PREFIX}/bin/ensure-autoai-audio"
  ln -sfn "${PREFIX}/bin/ensure-autoai-audio" "${HOME}/.local/bin/ensure-autoai-audio"
}
install_fonts() {
  if [ -d "${PREFIX}/usr/share/fonts/opentype/noto" ] || [ -d "${PREFIX}/usr/share/fonts/truetype/noto" ]; then
    copy_fonts_to_user
    return 0
  fi
  command -v apt-get >/dev/null 2>&1
  command -v dpkg-deb >/dev/null 2>&1
  # 中文只装一套 Noto CJK；西文保留 DejaVu。失败不阻断桌面。
  if ! extract_debs fonts-noto-cjk fonts-dejavu-core 2>/dev/null; then
    echo "中文字体解压未完全成功，将依赖系统已有字体" >&2
    return 1
  fi
  copy_fonts_to_user
  return 0
}
copy_fonts_to_user() {
  # 复制解压出的字体到用户字体目录：fontconfig 默认扫描 ~/.local/share/fonts，不依赖 overlay mount / 缓存。
  mkdir -p "${HOME}/.local/share/fonts" "${PREFIX}/usr/share/fonts/truetype/autoai"
  find "${PREFIX}/usr/share/fonts" -type f \( -name '*.ttc' -o -name '*.ttf' -o -name '*.otf' \) -exec cp -f {} "${HOME}/.local/share/fonts/" \; 2>/dev/null || true
  # 固定路径：中文出图只认这一套。
  NOTO=""
  for cand in \
    "${PREFIX}/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc" \
    "${HOME}/.local/share/fonts/NotoSansCJK-Regular.ttc" \
    /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc
  do
    if [ -f "$cand" ]; then
      NOTO="$cand"
      break
    fi
  done
  if [ -n "$NOTO" ]; then
    ln -sfn "$NOTO" "${PREFIX}/usr/share/fonts/truetype/autoai/CJKSans.ttc"
    ln -sfn "$NOTO" "${HOME}/.local/share/fonts/CJKSans.ttc"
    mkdir -p "${HOME}/.local/bin"
    printf '%s\n' '#!/bin/sh' 'echo "${AUTOAI_CJK_FONT:-'"${HOME}/.local/share/fonts/CJKSans.ttc"'}"' > "${HOME}/.local/bin/autoai-cjk-font"
    chmod +x "${HOME}/.local/bin/autoai-cjk-font"
  fi
}
write_chrome_desktop() {
  # 图标：chrome.deb 只带 /opt/google/chrome/product_logo_*.png（无 hicolor 主题图标）；
  # 复制到用户图标主题，让 Icon=google-chrome 可解析（对齐云桌面 apt 安装效果）。
  ICON_SRC="${PREFIX}/opt/google/chrome"
  ICON_DIR="${HOME}/.local/share/icons/hicolor"
  if [ -d "$ICON_SRC" ]; then
    for s in 16 24 32 48 64 128 256; do
      if [ -f "$ICON_SRC/product_logo_${s}.png" ]; then
        mkdir -p "$ICON_DIR/${s}x${s}/apps"
        cp -f "$ICON_SRC/product_logo_${s}.png" "$ICON_DIR/${s}x${s}/apps/google-chrome.png"
      fi
    done
  fi
  # 与云桌面 entrypoint 一致：桌面/ Dock 放带 CDP 的 Chrome，http/https 默认走它，避免 exo Web Browser 开无调试口实例。
  CHROME_DESK_NAME="google-chrome-cdp.desktop"
  CHROME_DESK_PATH="${HOME}/.local/share/applications/${CHROME_DESK_NAME}"
  mkdir -p "${HOME}/.local/share/applications" "${HOME}/Desktop"
  cat > "${CHROME_DESK_PATH}" <<DESK
[Desktop Entry]
Version=1.0
Type=Application
Name=Google Chrome
Comment=Cloud desktop browser (CDP :9222)
Exec=${HOME}/.local/bin/autoai-chrome %U
Icon=google-chrome
Terminal=false
Categories=Network;WebBrowser;
StartupNotify=true
DESK
  chmod +x "${CHROME_DESK_PATH}"
  cp "${CHROME_DESK_PATH}" "${HOME}/Desktop/chromium.desktop"
  chmod +x "${HOME}/Desktop/chromium.desktop"

  mkdir -p "${HOME}/.config"
  cat > "${HOME}/.config/mimeapps.list" <<MIME
[Default Applications]
text/html=${CHROME_DESK_NAME}
x-scheme-handler/http=${CHROME_DESK_NAME}
x-scheme-handler/https=${CHROME_DESK_NAME}
x-scheme-handler/about=${CHROME_DESK_NAME}
x-scheme-handler/unknown=${CHROME_DESK_NAME}
MIME
  mkdir -p "${HOME}/.config/xfce4"
  printf '%s\n' "WebBrowser=google-chrome-cdp" > "${HOME}/.config/xfce4/helpers.rc"

  # 每次安装都把面板/壁纸拉回云桌面默认布局（default.xml + Chrome Dock），宿主上残留的第三方启动器不再保留。
  align_xfce_look_to_cloud
  trust_desktop_files
}

# Dock 四个 launcher：从 elementary-xfce 取图拷到 launcher-N/icon.png，Icon= 写绝对路径。
# 面板对主题名 Icon=（org.xfce.*）继承不稳定，绝对路径是正路径。
pin_dock_launcher_icons() {
  local light="${PREFIX}/usr/share/icons/elementary-xfce"
  local panel="${HOME}/.config/xfce4/panel"
  local chrome_app="${HOME}/.local/share/applications/google-chrome-cdp.desktop"
  pin_one() {
    local launcher_dir="$1" src_name="$2"
    local src="" desk icon
    for src in \
      "${light}/apps/48/${src_name}.png" \
      "${light}/actions/48/${src_name}.png" \
      "${PREFIX}/opt/google/chrome/product_logo_48.png" \
      "/opt/google/chrome/product_logo_48.png" \
      "${PREFIX}/usr/share/icons/hicolor/48x48/apps/${src_name}.png" \
      "/usr/share/icons/hicolor/48x48/apps/${src_name}.png"
    do
      case "$src_name" in
        google-chrome) ;;
        *) case "$src" in */product_logo_*) continue ;; esac ;;
      esac
      [ -e "$src" ] || continue
      break
    done
    [ -e "$src" ] || return 0
    mkdir -p "${launcher_dir}"
    icon="${launcher_dir}/icon.png"
    cp -fL "$src" "$icon"
    desk=$(ls "${launcher_dir}"/*.desktop 2>/dev/null | head -1)
    [ -n "$desk" ] || return 0
    sed -i "s|^Icon=.*|Icon=${icon}|" "$desk"
    chmod +x "$desk" 2>/dev/null || true
  }
  pin_one "${panel}/launcher-17" "utilities-terminal"
  pin_one "${panel}/launcher-18" "system-file-manager"
  pin_one "${panel}/launcher-19" "google-chrome"
  pin_one "${panel}/launcher-20" "edit-find"
  if [ -f "${panel}/launcher-19/icon.png" ] && [ -f "${chrome_app}" ]; then
    sed -i "s|^Icon=.*|Icon=${panel}/launcher-19/icon.png|" "${chrome_app}" || true
  fi
  if [ -n "${DISPLAY:-}" ] && pgrep -u "$(id -u)" -x xfce4-panel >/dev/null 2>&1; then
    pkill -u "$(id -u)" -x xfce4-panel >/dev/null 2>&1 || true
  fi
}

align_xfce_look_to_cloud() {
  ensure_desktop_themes || echo "桌面主题未完全就绪，将尽量用已有图标" >&2
  PANEL_XML="${HOME}/.config/xfce4/xfconf/xfce-perchannel-xml/xfce4-panel.xml"
  PANEL_DIR="${HOME}/.config/xfce4/panel"
  DEFAULT_PANEL="${PREFIX}/etc/xdg/xfce4/panel/default.xml"
  mkdir -p "${HOME}/.config/xfce4/xfconf/xfce-perchannel-xml" "${PANEL_DIR}"
  if [ -f "$DEFAULT_PANEL" ]; then
    cp -f "$DEFAULT_PANEL" "${PANEL_XML}"
  elif [ -f /etc/xdg/xfce4/panel/default.xml ]; then
    cp -f /etc/xdg/xfce4/panel/default.xml "${PANEL_XML}"
  fi
  # Dock 只留云桌面那四个 launcher（终端 / 文件 / Chrome / 查找）；清掉额外 launcher-*。
  for d in "${PANEL_DIR}"/launcher-*; do
    [ -d "$d" ] || continue
    case "$(basename "$d")" in
      launcher-17|launcher-18|launcher-19|launcher-20) ;;
      *) rm -rf "$d" ;;
    esac
  done
  # 与云桌面相同的精简 .desktop（避免宿主大文件 + 图标主题找不到）。
  rm -rf "${PANEL_DIR}/launcher-17" "${PANEL_DIR}/launcher-18" "${PANEL_DIR}/launcher-19" "${PANEL_DIR}/launcher-20"
  mkdir -p "${PANEL_DIR}/launcher-17" "${PANEL_DIR}/launcher-18" "${PANEL_DIR}/launcher-19" "${PANEL_DIR}/launcher-20"
  cat > "${PANEL_DIR}/launcher-17/xfce4-terminal-emulator.desktop" <<'DESK'
[Desktop Entry]
Version=1.0
Type=Application
Exec=exo-open --launch TerminalEmulator
Icon=org.xfce.terminalemulator
StartupNotify=true
Terminal=false
Categories=Utility;X-XFCE;X-Xfce-Toplevel;
OnlyShowIn=XFCE;
Name=Terminal Emulator
Name[zh_CN]=终端模拟器
DESK
  cat > "${PANEL_DIR}/launcher-18/xfce4-file-manager.desktop" <<'DESK'
[Desktop Entry]
Version=1.0
Type=Application
Exec=exo-open --launch FileManager %u
Icon=org.xfce.filemanager
StartupNotify=true
Terminal=false
Categories=Utility;X-XFCE;X-Xfce-Toplevel;
OnlyShowIn=XFCE;
Name=File Manager
Name[zh_CN]=文件管理器
DESK
  cat > "${PANEL_DIR}/launcher-20/xfce4-appfinder.desktop" <<'DESK'
[Desktop Entry]
Version=1.0
Type=Application
Exec=xfce4-appfinder
Icon=org.xfce.appfinder
StartupNotify=true
Terminal=false
Categories=Utility;X-XFCE;
Name=Application Finder
Name[zh_CN]=应用程序查找器
DESK
  CHROME_DESK_PATH="${HOME}/.local/share/applications/google-chrome-cdp.desktop"
  if [ -f "${CHROME_DESK_PATH}" ]; then
    cp -f "${CHROME_DESK_PATH}" "${PANEL_DIR}/launcher-19/google-chrome-cdp.desktop"
  fi
  if [ -f "${PANEL_XML}" ]; then
    sed -i 's#xfce4-web-browser\.desktop#google-chrome-cdp.desktop#g' "${PANEL_XML}"
  fi
  pin_dock_launcher_icons
  cat > "${HOME}/.config/xfce4/xfconf/xfce-perchannel-xml/xsettings.xml" <<'XSETTINGS'
<?xml version="1.0" encoding="UTF-8"?>
<channel name="xsettings" version="1.0">
  <property name="Net" type="empty">
    <property name="ThemeName" type="string" value="Greybird"/>
    <property name="IconThemeName" type="string" value="elementary-xfce-dark"/>
  </property>
</channel>
XSETTINGS
  # 菜单标题与云桌面一致为 Applications（宿主若有 xfce4-panel.mo 会译成「所有应用程序」）。
  if [ -f "${PANEL_XML}" ]; then
    sed -i 's#<property name="plugin-1" type="string" value="applicationsmenu"/>#<property name="plugin-1" type="string" value="applicationsmenu">\n      <property name="button-title" type="string" value="Applications"/>\n    </property>#' "${PANEL_XML}"
  fi
  # 桌面图标：Chrome +「会话工作区」链接，对齐云桌面。
  mkdir -p "${HOME}/Desktop"
  if [ -f "${CHROME_DESK_PATH}" ]; then
    cp -f "${CHROME_DESK_PATH}" "${HOME}/Desktop/chromium.desktop"
    chmod +x "${HOME}/Desktop/chromium.desktop"
  fi
  for f in "${HOME}/Desktop"/*.desktop; do
    [ -f "$f" ] || continue
    case "$(basename "$f")" in
      chromium.desktop|google-chrome-cdp.desktop) ;;
      *) rm -f "$f" ;;
    esac
  done
  WS_LINK="${HOME}/Desktop/会话工作区"
  if [ ! -e "$WS_LINK" ]; then
    for cand in "${HOME}/workspace" /workspace; do
      if [ -d "$cand" ]; then
        ln -sfn "$cand" "$WS_LINK"
        break
      fi
    done
  fi
  # 壁纸：与云桌面同一张 xfce-verticals.png（PREFIX 或宿主均可）。
  WALL=""
  for cand in \
    "${PREFIX}/usr/share/backgrounds/xfce/xfce-verticals.png" \
    /usr/share/backgrounds/xfce/xfce-verticals.png
  do
    [ -f "$cand" ] && WALL="$cand" && break
  done
  DESK_XML="${HOME}/.config/xfce4/xfconf/xfce-perchannel-xml/xfce4-desktop.xml"
  mkdir -p "$(dirname "$DESK_XML")"
  WALL_PROP=""
  if [ -n "$WALL" ]; then
    WALL_PROP="${WALL}"
  fi
  cat > "${DESK_XML}" <<WALLXML
<?xml version="1.0" encoding="UTF-8"?>
<channel name="xfce4-desktop" version="1.0">
  <property name="desktop-icons" type="empty">
    <property name="style" type="int" value="2"/>
    <property name="icon-size" type="uint" value="48"/>
    <property name="file-icons" type="empty">
      <property name="show-home" type="bool" value="true"/>
      <property name="show-filesystem" type="bool" value="true"/>
      <property name="show-trash" type="bool" value="true"/>
      <property name="show-removable" type="bool" value="true"/>
    </property>
  </property>
  <property name="backdrop" type="empty">
    <property name="screen0" type="empty">
      <property name="monitorscreen" type="empty">
        <property name="workspace0" type="empty">
          <property name="color-style" type="int" value="0"/>
          <property name="image-style" type="int" value="5"/>
          <property name="last-image" type="string" value="${WALL_PROP}"/>
        </property>
      </property>
      <property name="monitorVNC-0" type="empty">
        <property name="workspace0" type="empty">
          <property name="color-style" type="int" value="0"/>
          <property name="image-style" type="int" value="5"/>
          <property name="last-image" type="string" value="${WALL_PROP}"/>
        </property>
      </property>
      <property name="monitor0" type="empty">
        <property name="workspace0" type="empty">
          <property name="color-style" type="int" value="0"/>
          <property name="image-style" type="int" value="5"/>
          <property name="last-image" type="string" value="${WALL_PROP}"/>
        </property>
      </property>
    </property>
  </property>
</channel>
WALLXML
}
trust_desktop_files() {
  mkdir -p "${HOME}/Desktop"
  for f in "${HOME}/Desktop"/*.desktop; do
    [ -f "$f" ] || continue
    chmod +x "$f"
    if command -v gio >/dev/null 2>&1; then
      gio set -t string "$f" metadata::trusted true 2>/dev/null || true
    elif [ -x "${PREFIX}/usr/bin/gio" ]; then
      "${PREFIX}/usr/bin/gio" set -t string "$f" metadata::trusted true 2>/dev/null || true
    fi
  done
}
write_a11y_files() {
  mkdir -p "${HOME}/.local/bin"
  # AT-SPI 控件树脚本（与云桌面 /usr/local/bin/autoai-a11y.py 同源），经 run-prefix 用解压出的 python3 + gi 运行。
  cat > "${HOME}/.local/bin/autoai-a11y.py" <<'A11Y_PY'
#!/usr/bin/env python3
# 云桌面 AT-SPI：导出 [eN] 控件树；按 elementIndex 给出屏内真实点按/按键坐标（不判业务成败）。
from __future__ import annotations

import json
import os
import sys

os.environ.setdefault("NO_AT_BRIDGE", "0")

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi  # noqa: E402

MAX_NODES = 400
MAX_DEPTH = 16


def role_of(obj) -> str:
    try:
        r = obj.get_role_name()
        return r if r else "unknown"
    except Exception:
        return "unknown"


def name_of(obj) -> str:
    try:
        n = obj.get_name() or ""
        return n.replace("\n", " ").strip()[:120]
    except Exception:
        return ""


def iface_names(obj) -> list:
    try:
        return list(obj.get_interfaces() or [])
    except Exception:
        return []


def value_of(obj) -> str:
    try:
        if "Text" in iface_names(obj) and hasattr(obj, "get_text"):
            n = 0
            try:
                n = int(obj.get_character_count())
            except Exception:
                pass
            if n > 0:
                return (obj.get_text(0, min(n, 80)) or "").replace("\n", " ").strip()
    except Exception:
        pass
    return ""


def extents_of(obj):
    """取屏幕框。过滤 AT-SPI 哨兵坐标与 0×0。"""
    for coord in (Atspi.CoordType.SCREEN, Atspi.CoordType.WINDOW, Atspi.CoordType.PARENT):
        try:
            e = obj.get_extents(coord)
        except Exception:
            continue
        if e is None:
            continue
        x, y, w, h = int(e.x), int(e.y), int(e.width), int(e.height)
        if w <= 1 and h <= 1 and (x < -100000 or y < -100000):
            continue
        if w <= 0 or h <= 0:
            continue
        if x < -100000 or y < -100000:
            continue
        return x, y, w, h
    return None


def screen_size():
    """当前 DISPLAY 像素尺寸，用于判断控件是否在可见屏内。"""
    import subprocess

    for cmd in (
        ["xdotool", "getdisplaygeometry"],
        ["bash", "-lc", "xdpyinfo 2>/dev/null | awk '/dimensions/{print $2; exit}'"],
    ):
        try:
            out = subprocess.check_output(cmd, text=True, timeout=3).strip()
            out = out.replace(" ", "x") if " " in out and "x" not in out else out
            if " " in out and "x" not in out:
                a, b = out.split()
                return int(a), int(b)
            if "x" in out:
                a, b = out.split("x", 1)
                return int(a), int(b)
        except Exception:
            continue
    return 0, 0


def on_screen(ext) -> bool:
    if not ext:
        return False
    x, y, w, h = ext
    sw, sh = screen_size()
    if sw <= 0 or sh <= 0:
        return True
    cx, cy = x + w // 2, y + h // 2
    return 0 <= cx < sw and 0 <= cy < sh


def action_count(obj) -> int:
    try:
        return int(obj.get_n_actions())
    except Exception:
        return 0


def action_name(obj, i: int) -> str:
    try:
        return (obj.get_action_name(i) or "").lower()
    except Exception:
        return ""


def list_actions(obj) -> list:
    out = []
    n = action_count(obj)
    for i in range(n):
        out.append(action_name(obj, i) or "")
    return out


def find_by_index(app_filter: str, want: str):
    """按与 dump 相同的编号规则找到 eN 对应节点。"""
    Atspi.init()
    desktop = Atspi.get_desktop(0)
    counter = [0]
    found = [None]

    def walk(obj, depth: int) -> None:
        if found[0] is not None or counter[0] >= MAX_NODES or depth > MAX_DEPTH:
            return
        counter[0] += 1
        idx = f"e{counter[0]}"
        if idx == want:
            found[0] = obj
            return
        try:
            n = int(obj.get_child_count())
        except Exception:
            return
        role = role_of(obj)
        cap = 20 if role in ("menu", "menu bar", "menu item") else 80
        for i in range(min(n, cap)):
            if found[0] is not None or counter[0] >= MAX_NODES:
                break
            try:
                child = obj.get_child_at_index(i)
            except Exception:
                continue
            if child is not None:
                walk(child, depth + 1)

    for root in iter_app_roots(desktop, app_filter):
        walk(root, 0)
        if found[0] is not None:
            break
    return found[0]


def iter_app_roots(desktop, app_filter: str):
    filt = (app_filter or "").strip().lower()
    if filt in ("", "desktop", "full", "screen"):
        return [desktop]
    matched = []
    try:
        n_app = int(desktop.get_child_count())
    except Exception:
        n_app = 0
    for i in range(n_app):
        try:
            app = desktop.get_child_at_index(i)
        except Exception:
            continue
        if app is None:
            continue
        label = (name_of(app) + " " + role_of(app)).lower()
        hit = filt in label or filt in name_of(app).lower()
        if not hit:
            try:
                nc = int(app.get_child_count())
            except Exception:
                nc = 0
            for j in range(min(nc, 40)):
                try:
                    win = app.get_child_at_index(j)
                except Exception:
                    continue
                if win is not None and filt in name_of(win).lower():
                    hit = True
                    break
        if hit:
            matched.append(app)
    return matched if matched else [desktop]


def dump_tree(app_filter: str) -> tuple[str, dict]:
    Atspi.init()
    desktop = Atspi.get_desktop(0)
    lines: list[str] = []
    handles: dict[str, dict] = {}
    counter = [0]

    def emit(obj, depth: int) -> None:
        if counter[0] >= MAX_NODES or depth > MAX_DEPTH:
            return
        counter[0] += 1
        idx = f"e{counter[0]}"
        role = role_of(obj)
        title = name_of(obj)
        value = value_of(obj)
        ext = extents_of(obj)
        actions = list_actions(obj)
        indent = "  " * depth
        line = f"{indent}[{idx}] {role}"
        if title:
            line += f" title={title!r}"
        if value:
            line += f" value={value!r}"
        if actions:
            line += f" actions={actions!r}"
        h = {"role": role, "name": title, "actions": actions}
        if ext:
            x, y, w, hgt = ext
            line += f" x={x} y={y} w={w} h={hgt}"
            h.update({"x": x, "y": y, "w": w, "h": hgt, "cx": x + w // 2, "cy": y + hgt // 2})
        handles[idx] = h
        lines.append(line)

        try:
            n = int(obj.get_child_count())
        except Exception:
            return
        cap = 20 if role in ("menu", "menu bar", "menu item") else 80
        for i in range(min(n, cap)):
            if counter[0] >= MAX_NODES:
                break
            try:
                child = obj.get_child_at_index(i)
            except Exception:
                continue
            if child is not None:
                emit(child, depth + 1)

    filt = (app_filter or "").strip().lower()
    if filt in ("", "desktop", "full", "screen"):
        emit(desktop, 0)
    else:
        roots = iter_app_roots(desktop, app_filter)
        if roots == [desktop]:
            lines.append(f"(no AT-SPI app matched filter={app_filter!r}; dumping desktop)")
        for root in roots:
            emit(root, 0)

    if counter[0] >= MAX_NODES:
        lines.append(f"(AT-SPI truncated at {MAX_NODES} nodes)")
    return "\n".join(lines), handles


def act_element(app_filter: str, index: str, action: str, text: str) -> dict:
    """解析动作目标并给出真实输入参数。此处不判定业务成败。"""
    obj = find_by_index(app_filter, index)
    if obj is None:
        return {"ok": False, "error": f"elementIndex {index} not found under app={app_filter!r}"}
    action = (action or "click").lower()
    ext = extents_of(obj)

    if action == "click":
        if not ext:
            return {"ok": False, "error": f"{index}: no screen bounds"}
        if not on_screen(ext):
            x, y, w, h = ext
            return {
                "ok": False,
                "error": f"{index}: control off visible screen (x={x} y={y} w={w} h={h})",
            }
        x, y, w, h = ext
        return {
            "ok": True,
            "via": "coords",
            "cx": x + w // 2,
            "cy": y + h // 2,
        }

    if action in ("setvalue", "type", "selecttext"):
        if text is None:
            text = ""
        if not ext or not on_screen(ext):
            if ext:
                x, y, w, h = ext
                return {
                    "ok": False,
                    "error": f"{index}: control off visible screen (x={x} y={y} w={w} h={h})",
                }
            return {"ok": False, "error": f"{index}: no screen bounds"}
        x, y, w, h = ext
        return {
            "ok": True,
            "via": "coords+type",
            "cx": x + w // 2,
            "cy": y + h // 2,
            "text": text,
            "replace": action == "setvalue",
        }

    return {"ok": False, "error": f"unsupported action {action}"}


def main() -> int:
    argv = sys.argv[1:]
    if argv and argv[0] == "--act":
        if len(argv) < 4:
            print(json.dumps({"ok": False, "error": "usage: --act <app> <eN> <action> [text]"}))
            return 2
        app, index, action = argv[1], argv[2], argv[3]
        text = " ".join(argv[4:]) if len(argv) > 4 else ""
        try:
            result = act_element(app, index, action, text)
        except Exception as e:
            result = {"ok": False, "error": str(e)}
        print(json.dumps(result, ensure_ascii=False))
        return 0 if result.get("ok") else 1

    app = argv[0] if argv else ""
    try:
        text, handles = dump_tree(app)
    except Exception as e:
        print(f"mode=ax\nAT-SPI dump failed: {e}")
        print("<<<HANDLES>>>")
        print("{}")
        return 1
    print("mode=ax")
    print("Use ComputerGetState(app=<ListApps name>) then ComputerAct with elementIndex only for click/type/setValue.")
    print(f"app={app or 'desktop'}")
    print(text)
    print("<<<HANDLES>>>")
    print(json.dumps(handles, ensure_ascii=False, separators=(",", ":")))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
A11Y_PY
  chmod +x "${HOME}/.local/bin/autoai-a11y.py"
  # 可执行包装：经 run-prefix 用解压出的 python3 + gi，保证与云桌面镜像同源。
  cat > "${HOME}/.local/bin/autoai-a11y" <<EOF
#!/bin/sh
PREFIX="\${HOME}/.autoai/desktop"
export NO_AT_BRIDGE=0
exec "\${PREFIX}/run-prefix" python3 "\${HOME}/.local/bin/autoai-a11y.py" "\$@"
EOF
  chmod +x "${HOME}/.local/bin/autoai-a11y"
}
# 从云桌面镜像按 Dockerfile 包面把文件播进 PREFIX（不依赖目标机 apt 源）。
seed_prefix_from_image() {
  command -v docker >/dev/null 2>&1 || return 1
  docker image inspect "$DESKTOP_IMAGE" >/dev/null 2>&1 || return 1
  mkdir -p "$PREFIX"
  echo "从 ${DESKTOP_IMAGE} 播种 ~/.autoai/desktop" >&2
  docker run --rm \
    -v "${PREFIX}:/prefix" \
    --entrypoint bash \
    "$DESKTOP_IMAGE" \
    -c '
set -euo pipefail
pkgs="xfce4 xfce4-terminal dbus-x11 exo-utils xvfb x11-xserver-utils xkb-data x11-xkb-utils xserver-common
  xdotool xclip imagemagick scrot at-spi2-core libatk-adaptor gir1.2-atspi-2.0 python3-gi python3
  fonts-dejavu-core fonts-noto-cjk language-pack-zh-hans locales
  fcitx5 fcitx5-chinese-addons fcitx5-frontend-gtk3 fcitx5-frontend-gtk4
  git openssh-client jq curl wget ca-certificates socat dbus"
copy_path() {
  f="$1"
  [ -e "$f" ] || return 0
  if [ -d "$f" ] && [ ! -L "$f" ]; then
    mkdir -p "/prefix${f}"
    return 0
  fi
  mkdir -p "/prefix$(dirname "$f")"
  cp -a "$f" "/prefix${f}"
}
for pkg in $pkgs; do
  dpkg -L "$pkg" 2>/dev/null | while read -r f; do
    case "$f" in
      /usr/*|/bin/*|/sbin/*|/lib/*|/lib64/*|/etc/xdg/*) copy_path "$f" ;;
    esac
  done
done
for f in /usr/local/bin/autoai-chrome /usr/local/bin/bun /usr/local/bin/bunx /usr/local/bin/docker; do
  copy_path "$f"
done
if [ -d /usr/local/lib/docker ]; then
  mkdir -p /prefix/usr/local/lib
  cp -a /usr/local/lib/docker /prefix/usr/local/lib/
fi
if [ -d /opt/google/chrome ]; then
  mkdir -p /prefix/opt/google
  cp -a /opt/google/chrome /prefix/opt/google/
fi
'
  prefix_has_bin startxfce4 && prefix_has_bin exo-open && prefix_has_bin Xvfb
}

write_run_prefix() {
  LIBARCH="$(lib_multiarch)"
  cat > "${PREFIX}/run-prefix" <<EOF
#!/bin/sh
PREFIX="\${HOME}/.autoai/desktop"
LIBARCH="${LIBARCH}"
export PATH="\${PREFIX}/usr/bin:\${PREFIX}/bin:\${PREFIX}/usr/local/bin:\${PATH:-/usr/bin:/bin}"
export LD_LIBRARY_PATH="\${PREFIX}/usr/lib/\${LIBARCH}/pulseaudio:\${PREFIX}/usr/lib/\${LIBARCH}:\${PREFIX}/usr/lib:\${PREFIX}/lib/\${LIBARCH}:\${PREFIX}/lib:\${LD_LIBRARY_PATH:-}"
export XDG_DATA_DIRS="\${PREFIX}/usr/share:\${HOME}/.local/share:\${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
export XDG_CONFIG_DIRS="\${PREFIX}/etc/xdg:\${XDG_CONFIG_DIRS:-/etc/xdg}"
export GI_TYPELIB_PATH="\${PREFIX}/usr/lib/\${LIBARCH}/girepository-1.0:\${PREFIX}/usr/lib/girepository-1.0:\${GI_TYPELIB_PATH:-}"
export GSETTINGS_SCHEMA_DIR="\${PREFIX}/usr/share/glib-2.0/schemas:\${GSETTINGS_SCHEMA_DIR:-}"
export GDK_PIXBUF_MODULE_FILE="\${PREFIX}/usr/lib/\${LIBARCH}/gdk-pixbuf-2.0/2.10.0/loaders.cache"
if [ ! -f "\${GDK_PIXBUF_MODULE_FILE}" ]; then
  unset GDK_PIXBUF_MODULE_FILE
fi
exec "\$@"
EOF
  chmod +x "${PREFIX}/run-prefix"
  rm -f "${PREFIX}/run-prefix-inner"
}

write_session_common_head() {
  # $1 = XDG_CURRENT_DESKTOP value
  path_export="export PATH=\"${HOME}/.local/bin:${PREFIX}/usr/bin:${PREFIX}/bin:/usr/bin:/bin\""
  if [ "$1" = "UKUI" ]; then
    path_export="export PATH=\"${HOME}/.local/bin:/usr/bin:/bin:${PREFIX}/usr/bin:${PREFIX}/bin\""
  fi
  cat <<EOF
#!/bin/sh
unset SESSION_MANAGER
unset DBUS_SESSION_BUS_ADDRESS
if locale -a 2>/dev/null | grep -qiE '^zh_CN(\\.utf8)?$'; then
  export LANG="zh_CN.UTF-8" LC_ALL="zh_CN.UTF-8" LANGUAGE="zh_CN:zh"
else
  export LANG="C.UTF-8" LC_ALL="C.UTF-8"
fi
export AUTOAI_CJK_FONT="\${AUTOAI_CJK_FONT:-${HOME}/.local/share/fonts/CJKSans.ttc}"
export XDG_SESSION_TYPE=x11
export XDG_CURRENT_DESKTOP=$1
export DESKTOP_SESSION=\$(echo "$1" | tr 'A-Z' 'a-z')
export NO_AT_BRIDGE=0
export GTK_IM_MODULE=fcitx QT_IM_MODULE=fcitx XMODIFIERS=@im=fcitx
export GTK_MODULES="\${GTK_MODULES:-}:gail:atk-bridge"
${path_export}
if command -v fc-cache >/dev/null 2>&1; then
  fc-cache -f >/dev/null 2>&1 || true
fi
if [ -x ${PREFIX}/usr/libexec/at-spi-bus-launcher ]; then
  ${PREFIX}/usr/libexec/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
elif [ -x /usr/libexec/at-spi-bus-launcher ]; then
  /usr/libexec/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
elif [ -x /usr/lib/at-spi2-core/at-spi-bus-launcher ]; then
  /usr/lib/at-spi2-core/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
fi
if [ -x ${PREFIX}/usr/bin/fcitx5 ]; then
  ${PREFIX}/usr/bin/fcitx5 -d --replace >/dev/null 2>&1 || true
elif command -v fcitx5 >/dev/null 2>&1; then
  fcitx5 -d --replace >/dev/null 2>&1 || true
elif command -v fcitx >/dev/null 2>&1; then
  fcitx -d >/dev/null 2>&1 || true
fi
if [ -x ${PREFIX}/bin/ensure-autoai-audio ]; then
  ${PREFIX}/bin/ensure-autoai-audio >/tmp/autoai-audio-ensure.log 2>&1 || true
elif [ -x ${HOME}/.local/bin/ensure-autoai-audio ]; then
  ${HOME}/.local/bin/ensure-autoai-audio >/tmp/autoai-audio-ensure.log 2>&1 || true
fi
EOF
}

write_desktop_launchers() {
  desktop="$1" # XFCE | UKUI
  session_bin="$2"
  mkdir -p "${HOME}/.local/bin"
  if prefix_has_bin Xvfb; then
    printf '#!/bin/sh\nexec %s/run-prefix %s/usr/bin/Xvfb "$@"\n' "$PREFIX" "$PREFIX" > "${HOME}/.local/bin/Xvfb"
  elif host_has_bin Xvfb; then
    printf '#!/bin/sh\nexec /usr/bin/Xvfb "$@"\n' > "${HOME}/.local/bin/Xvfb"
  fi
  chmod +x "${HOME}/.local/bin/Xvfb" 2>/dev/null || true
  session_exec="${PREFIX}/run-prefix ${PREFIX}/start-session"
  if [ "$desktop" = "UKUI" ]; then
    # 宿主 UKUI 用系统库；PREFIX 只提供 Xvfb 等辅助件。
    session_exec="${PREFIX}/start-session"
  fi
  cat > "${HOME}/.local/bin/autoai-desktop-session" <<EOF
#!/bin/sh
unset SESSION_MANAGER
unset DBUS_SESSION_BUS_ADDRESS
export XDG_SESSION_TYPE=x11
export XDG_CURRENT_DESKTOP=${desktop}
exec ${session_exec} "\$@"
EOF
  cp -f "${HOME}/.local/bin/autoai-desktop-session" "${HOME}/.local/bin/startxfce4"
  chmod +x "${HOME}/.local/bin/autoai-desktop-session" "${HOME}/.local/bin/startxfce4"
  : "${session_bin}"
}

write_virtual_session_files() {
  write_run_prefix
  if is_kylin; then
    write_ukui_session_files
  else
    write_xfce_session_files
  fi
}

write_xfce_session_files() {
  mkdir -p "${HOME}/.config/xfce4"
  if [ -f "${PREFIX}/etc/xdg/xfce4/xinitrc" ]; then
    cp -f "${PREFIX}/etc/xdg/xfce4/xinitrc" "${HOME}/.config/xfce4/xinitrc"
    chmod +x "${HOME}/.config/xfce4/xinitrc"
  fi
  {
    write_session_common_head XFCE
    cat <<EOF
if [ -x ${PREFIX}/usr/bin/dbus-run-session ]; then
  exec ${PREFIX}/usr/bin/dbus-run-session -- ${PREFIX}/usr/bin/startxfce4 "\$@"
fi
if command -v dbus-run-session >/dev/null 2>&1; then
  exec dbus-run-session -- ${PREFIX}/usr/bin/startxfce4 "\$@"
fi
if [ -x ${PREFIX}/usr/bin/dbus-launch ]; then
  exec ${PREFIX}/usr/bin/dbus-launch --exit-with-session ${PREFIX}/usr/bin/startxfce4 "\$@"
fi
exec dbus-launch --exit-with-session ${PREFIX}/usr/bin/startxfce4 "\$@"
EOF
  } > "${PREFIX}/start-session"
  chmod +x "${PREFIX}/start-session"
  write_desktop_launchers XFCE startxfce4
}

write_ukui_session_files() {
  UKUI_BIN="$(command -v ukui-session 2>/dev/null || true)"
  if [ -z "$UKUI_BIN" ] && [ -x /usr/bin/ukui-session ]; then
    UKUI_BIN=/usr/bin/ukui-session
  fi
  if [ -z "$UKUI_BIN" ] && command -v startukui >/dev/null 2>&1; then
    UKUI_BIN="$(command -v startukui)"
  fi
  [ -n "$UKUI_BIN" ] || { echo "缺少 ukui-session" >&2; return 1; }
  {
    write_session_common_head UKUI
    cat <<EOF
export QT_QPA_PLATFORMTHEME="\${QT_QPA_PLATFORMTHEME:-gtk3}"
if command -v dbus-run-session >/dev/null 2>&1; then
  exec dbus-run-session -- ${UKUI_BIN} "\$@"
fi
if command -v dbus-launch >/dev/null 2>&1; then
  exec dbus-launch --exit-with-session ${UKUI_BIN} "\$@"
fi
exec ${UKUI_BIN} "\$@"
EOF
  } > "${PREFIX}/start-session"
  chmod +x "${PREFIX}/start-session"
  write_desktop_launchers UKUI ukui-session
}

ensure_kylin_apt_sources() {
  command -v apt-get >/dev/null 2>&1 || return 1
  if apt-get update -qq >/dev/null 2>&1; then
    return 0
  fi
  echo "写入麒麟官方源 ${KYLIN_APT_MIRROR}" >&2
  printf '%s\n' \
    "deb ${KYLIN_APT_MIRROR} 10.1 main restricted universe multiverse" \
    "deb ${KYLIN_APT_MIRROR} 10.1-2203-hwe-updates main restricted universe multiverse" \
    > /tmp/autoai-kylin.list
  if [ -w /etc/apt/sources.list ]; then
    cp -f /tmp/autoai-kylin.list /etc/apt/sources.list
  elif command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
    sudo -n cp -f /tmp/autoai-kylin.list /etc/apt/sources.list
  else
    echo "无法改写 apt 源，请本机配置可访问的麒麟软件源" >&2
    return 1
  fi
  apt-get update -qq
}

install_kylin_ukui() {
  if have_bin ukui-session || have_bin startukui; then
    echo "使用宿主 UKUI 会话" >&2
    return 0
  fi
  ensure_kylin_apt_sources || return 1
  export DEBIAN_FRONTEND=noninteractive
  if command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
    sudo -n apt-get install -y --no-install-recommends ukui-session-manager xvfb dbus-x11 \
      || sudo -n apt-get install -y ukui-session-manager xvfb dbus-x11
  else
    apt-get install -y --no-install-recommends ukui-session-manager xvfb dbus-x11 \
      || apt-get install -y ukui-session-manager xvfb dbus-x11
  fi
  have_bin ukui-session || have_bin startukui
}

install_kylin_xvfb() {
  have_bin Xvfb && return 0
  [ -n "${DISPLAY:-}" ] && return 0
  if seed_prefix_from_image && prefix_has_bin Xvfb; then
    echo "已从 ${DESKTOP_IMAGE} 播种 Xvfb" >&2
    return 0
  fi
  extract_debs xvfb xserver-common xkb-data x11-xkb-utils libxfont2 libpixman-1-0 libx11-6 libxext6 libxau6 libxdmcp6 \
    || ensure_prefix_bins Xvfb -- xvfb || {
      ensure_kylin_apt_sources || true
      if command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
        sudo -n apt-get install -y --no-install-recommends xvfb
      else
        apt-get install -y --no-install-recommends xvfb
      fi
    }
  have_bin Xvfb
}

# 仅重启本机由 ~/.local/bin/Xvfb 拉起的虚拟桌面，并重新拉起会话。
restart_owned_virtual_desktop() {
  if ! command -v pgrep >/dev/null 2>&1; then
    return 0
  fi
  if ! pgrep -f "${HOME}/.local/bin/Xvfb" >/dev/null 2>&1; then
    return 0
  fi
  if pgrep -x xfce4-session >/dev/null 2>&1; then
    pkill -x xfce4-panel 2>/dev/null || true
    pkill -x xfdesktop 2>/dev/null || true
    pkill -x xfwm4 2>/dev/null || true
    pkill -x xfsettingsd 2>/dev/null || true
    pkill -x xfce4-session 2>/dev/null || true
    sleep 1
  fi
  if pgrep -x ukui-session >/dev/null 2>&1; then
    pkill -x ukui-panel 2>/dev/null || true
    pkill -x ukui-menu 2>/dev/null || true
    pkill -x peony-qt-desktop 2>/dev/null || true
    pkill -x ukui-kwin_x11 2>/dev/null || true
    pkill -x ukui-session 2>/dev/null || true
    sleep 1
  fi
  disp=""
  if [ -f "${HOME}/.config/autoai/desktop-session.json" ]; then
    disp="$(sed -n 's/.*"display"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "${HOME}/.config/autoai/desktop-session.json" | head -1)"
  fi
  disp="${disp:-${DISPLAY:-}}"
  launcher=""
  if [ -x "${HOME}/.local/bin/autoai-desktop-session" ]; then
    launcher="${HOME}/.local/bin/autoai-desktop-session"
  elif [ -x "${HOME}/.local/bin/startxfce4" ]; then
    launcher="${HOME}/.local/bin/startxfce4"
  fi
  if [ -n "$disp" ] && [ -n "$launcher" ]; then
    DISPLAY="$disp" nohup "$launcher" >/tmp/autoai-desktop-restart.log 2>&1 &
  fi
}

need_core_desktop_bins() {
  if is_kylin; then
    if ! have_bin Xvfb && ! have_bin Xorg && [ -z "${DISPLAY:-}" ]; then
      return 0
    fi
    if ! have_bin ukui-session && ! have_bin startukui; then
      return 0
    fi
    if ! have_bin dbus-run-session && ! have_bin dbus-launch; then
      return 0
    fi
    return 1
  fi
  if ! have_bin Xvfb && ! have_bin Xorg && [ -z "${DISPLAY:-}" ]; then
    return 0
  fi
  if ! have_bin startxfce4; then return 0; fi
  if ! have_bin exo-open; then return 0; fi
  if ! have_bin dbus-run-session; then return 0; fi
  if ! have_bin dbus-launch; then return 0; fi
  return 1
}

install_core_desktop_bins() {
  if is_kylin; then
    install_kylin_xvfb || { echo "麒麟环境缺少 Xvfb" >&2; exit 1; }
    install_kylin_ukui || { echo "麒麟环境缺少 ukui-session；请安装 ukui-session-manager 或桌面组件" >&2; exit 1; }
    have_bin dbus-run-session || have_bin dbus-launch || {
      extract_debs dbus dbus-x11 || ensure_prefix_bins dbus-run-session dbus-launch -- dbus dbus-x11 || true
    }
    have_bin dbus-run-session || have_bin dbus-launch || { echo "缺少 dbus-run-session/dbus-launch" >&2; exit 1; }
    return 0
  fi
  if ! need_core_desktop_bins; then
    return 0
  fi
  if seed_prefix_from_image; then
    echo "镜像播种完成" >&2
  else
    echo "镜像不可用，改走 apt 解压" >&2
    if ! have_bin Xvfb && ! have_bin Xorg && [ -z "${DISPLAY:-}" ]; then
      extract_debs xvfb xserver-common xkb-data x11-xkb-utils libxfont2 libpixman-1-0 libx11-6 libxext6 libxau6 libxdmcp6 \
        || { echo "Xvfb 组件安装失败" >&2; exit 1; }
    fi
    if ! have_bin startxfce4 || ! have_bin dbus-launch || ! have_bin exo-open || ! have_bin dbus-run-session; then
      # shellcheck disable=SC2046
      extract_debs $(xfce_debs) || { echo "XFCE 组件安装失败" >&2; exit 1; }
    fi
    ensure_prefix_bins exo-open -- exo-utils || { echo "缺少 exo-open" >&2; exit 1; }
    ensure_prefix_bins startxfce4 dbus-launch dbus-run-session -- xfce4 xfce4-terminal dbus-x11 dbus \
      || { echo "缺少 startxfce4/dbus" >&2; exit 1; }
  fi
  have_bin startxfce4 || { echo "缺少 startxfce4" >&2; exit 1; }
  have_bin exo-open || { echo "缺少 exo-open" >&2; exit 1; }
  have_bin dbus-run-session || { echo "缺少 dbus-run-session" >&2; exit 1; }
  have_bin dbus-launch || { echo "缺少 dbus-launch" >&2; exit 1; }
  have_bin Xvfb || have_bin Xorg || [ -n "${DISPLAY:-}" ] || { echo "缺少 X 显示（Xvfb/宿主 DISPLAY）" >&2; exit 1; }
}

install_linux_runtime_desktop() {
  install_core_desktop_bins
  install_x11_utils || echo "x11-xserver-utils 未就绪" >&2
  install_chrome || echo "Chrome 未就绪" >&2
  write_chrome_wrapper
  install_input_tools || echo "xclip/xdotool 未就绪" >&2
  install_screenshot_tools || echo "截图工具未就绪" >&2
  install_base_cli || echo "基础 CLI 未完全就绪，将依赖宿主" >&2
  install_socat || echo "socat 未就绪" >&2
  install_fcitx || echo "fcitx5 未就绪" >&2
  install_a11y || echo "AT-SPI 未就绪" >&2
  install_fonts || echo "中文字体未就绪，中文显示可能异常" >&2
  install_locale_pack || true
  install_pulse_audio || echo "PulseAudio 未就绪，虚拟声卡将跳过" >&2
  write_autoai_audio_ensure
  write_prefix_tool_wrappers
  install_bun || echo "bun 未就绪" >&2
  install_docker_cli || echo "docker CLI 未就绪" >&2
  write_a11y_files
  write_chrome_desktop
  trust_desktop_files
  write_virtual_session_files
  if is_kylin; then
    have_bin ukui-session || have_bin startukui || { echo "缺少 ukui-session" >&2; exit 1; }
    have_bin dbus-run-session || have_bin dbus-launch || { echo "缺少 dbus 会话工具" >&2; exit 1; }
  else
    have_bin startxfce4 || { echo "缺少 startxfce4" >&2; exit 1; }
    have_bin exo-open || { echo "缺少 exo-open" >&2; exit 1; }
    have_bin dbus-run-session || { echo "缺少 dbus-run-session" >&2; exit 1; }
    have_bin dbus-launch || { echo "缺少 dbus-launch" >&2; exit 1; }
  fi
  have_bin Xvfb || have_bin Xorg || [ -n "${DISPLAY:-}" ] || { echo "缺少 X 显示（Xvfb/宿主 DISPLAY）" >&2; exit 1; }
  test -x "${HOME}/.local/bin/autoai-chrome"
  test -x "${HOME}/.local/bin/Xvfb"
  test -x "${HOME}/.local/bin/autoai-desktop-session"
  test -x "${HOME}/.local/bin/startxfce4"
  test -x "${PREFIX}/start-session"
  restart_owned_virtual_desktop
}

install_linux_runtime_desktop
