#!/usr/bin/env bash
# 银河麒麟云桌面：Xvfb + UKUI，画面与输入经 autoai-runtime 的 rc/2 远控通道。
# 容器在独立 bridge 网络内：CDP 转发口监听 0.0.0.0，由网关以 127.0.0.1 端口映射访问。
set -euo pipefail

export HOME="${HOME:-/home/autoai}"
export USER="${USER:-autoai}"
export TZ="${TZ:-Asia/Shanghai}"
export LANG="${LANG:-zh_CN.UTF-8}"
export LC_ALL="${LC_ALL:-zh_CN.UTF-8}"
export LANGUAGE="${LANGUAGE:-zh_CN:zh}"
export AUTOAI_CJK_FONT="${AUTOAI_CJK_FONT:-/usr/share/fonts/truetype/autoai/CJKSans.ttc}"
export XDG_CURRENT_DESKTOP="${XDG_CURRENT_DESKTOP:-UKUI}"
export DESKTOP_SESSION="${DESKTOP_SESSION:-ukui}"
export XDG_SESSION_DESKTOP="${XDG_SESSION_DESKTOP:-ukui}"
export XDG_SESSION_TYPE=x11
GEOMETRY="${GEOMETRY:-1280x800}"
DISPLAY_NUM="${DISPLAY_NUM:-1}"
CHROME_CDP_PORT="${CHROME_CDP_PORT:-17080}"
CHROME_CDP_LOCAL_PORT=9222
export DISPLAY=":${DISPLAY_NUM}"

mkdir -p "$HOME/.config/autoai" "$HOME/Desktop" /tmp/.X11-unix
chmod 1777 /tmp/.X11-unix || true

# 持久化机器标识：runtime 据此计算稳定 deviceId；容器重建不换 id。
# /etc/machine-id 由镜像构建时生成（容器用户无权改写）。
MACHINE_ID_FILE="$HOME/.config/autoai/machine-id"
if [ ! -s "$MACHINE_ID_FILE" ]; then
  if [ -r /etc/machine-id ] && [ -s /etc/machine-id ]; then
    tr -d '[:space:]' </etc/machine-id >"$MACHINE_ID_FILE"
  else
    (cat /proc/sys/kernel/random/uuid 2>/dev/null || openssl rand -hex 16) | tr -d '[:space:]-' >"$MACHINE_ID_FILE"
  fi
fi
chmod 644 "$MACHINE_ID_FILE"

printf '%s\n' "$CHROME_CDP_PORT" > "$HOME/.config/autoai/chrome-cdp-port"

CHROME_BIN=""
for cand in google-chrome-stable google-chrome chromium-browser chromium; do
  if command -v "$cand" >/dev/null 2>&1; then
    CHROME_BIN="$(command -v "$cand")"
    break
  fi
done
if [ -n "$CHROME_BIN" ]; then
  rm -f "$HOME/.chrome-profile/SingletonLock" "$HOME/.chrome-profile/SingletonCookie" "$HOME/.chrome-profile/SingletonSocket"
  CHROME_DESK_NAME="google-chrome-cdp.desktop"
  CHROME_DESK_PATH="$HOME/.local/share/applications/${CHROME_DESK_NAME}"
  mkdir -p "$HOME/.local/share/applications" "$HOME/Desktop"
  cat > "$CHROME_DESK_PATH" <<DESK
[Desktop Entry]
Version=1.0
Type=Application
Name=Google Chrome
Comment=Kylin cloud desktop browser (CDP :${CHROME_CDP_PORT})
Exec=/usr/local/bin/autoai-chrome %U
Icon=google-chrome
Terminal=false
Categories=Network;WebBrowser;
StartupNotify=true
DESK
  chmod +x "$CHROME_DESK_PATH"
  cp "$CHROME_DESK_PATH" "$HOME/Desktop/chromium.desktop"
  chmod +x "$HOME/Desktop/chromium.desktop"
  for f in "$HOME/Desktop"/*.desktop; do
    [ -f "$f" ] || continue
    chmod +x "$f"
    if command -v gio >/dev/null 2>&1; then
      gio set -t string "$f" metadata::trusted true 2>/dev/null || true
    fi
  done
  mkdir -p "$HOME/.config"
  cat > "$HOME/.config/mimeapps.list" <<MIME
[Default Applications]
text/html=${CHROME_DESK_NAME}
x-scheme-handler/http=${CHROME_DESK_NAME}
x-scheme-handler/https=${CHROME_DESK_NAME}
x-scheme-handler/about=${CHROME_DESK_NAME}
x-scheme-handler/unknown=${CHROME_DESK_NAME}
MIME
fi

rm -f "/tmp/.X${DISPLAY_NUM}-lock" "/tmp/.X11-unix/X${DISPLAY_NUM}" 2>/dev/null || true
Xvfb "$DISPLAY" -screen 0 "${GEOMETRY}x24" -nolisten tcp -ac >/tmp/xvfb.log 2>&1 &
for _ in $(seq 1 50); do
  [ -e "/tmp/.X11-unix/X${DISPLAY_NUM}" ] && break
  sleep 0.1
done

# 系统总线：容器用户无权绑定 /var/run/dbus，改用私有 socket；UKUI 组件经 DBUS_SYSTEM_BUS_ADDRESS 连接。
SYS_BUS_SOCK="/tmp/autoai-system-bus"
SYS_BUS_CONF="/tmp/autoai-system-bus.conf"
rm -f "$SYS_BUS_SOCK"
cat > "$SYS_BUS_CONF" <<EOF
<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-BUS Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>system</type>
  <listen>unix:path=${SYS_BUS_SOCK}</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow receive_sender="*"/>
    <allow own="*"/>
  </policy>
</busconfig>
EOF
if command -v dbus-daemon >/dev/null 2>&1; then
  dbus-daemon --config-file="$SYS_BUS_CONF" --fork --nopidfile >/tmp/autoai-system-bus.log 2>&1 || true
fi
export DBUS_SYSTEM_BUS_ADDRESS="unix:path=${SYS_BUS_SOCK}"

(
  cd "$HOME"
  while true; do
    /usr/local/bin/autoai-runtime || true
    sleep 2
  done
) >>/tmp/autoai-runtime.log 2>&1 &

(
  unset SESSION_MANAGER
  unset DBUS_SESSION_BUS_ADDRESS
  export NO_AT_BRIDGE=0
  export GTK_MODULES="${GTK_MODULES:-}:gail:atk-bridge"
  export QT_QPA_PLATFORMTHEME="${QT_QPA_PLATFORMTHEME:-gtk3}"
  export XDG_DATA_DIRS="${XDG_DATA_DIRS:-/usr/local/share:/usr/share}"
  if [ -x /usr/libexec/at-spi-bus-launcher ]; then
    /usr/libexec/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
  elif [ -x /usr/lib/at-spi2-core/at-spi-bus-launcher ]; then
    /usr/lib/at-spi2-core/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
  fi
  if command -v fcitx5 >/dev/null 2>&1; then
    fcitx5 -d --replace >/dev/null 2>&1 || true
  elif command -v fcitx >/dev/null 2>&1; then
    fcitx -d >/dev/null 2>&1 || true
  fi
  if [ -x /usr/local/bin/ensure-autoai-audio ]; then
    /usr/local/bin/ensure-autoai-audio >/tmp/autoai-audio-ensure.log 2>&1 || true
  fi

  SESSION_CMD=ukui-session
  if ! command -v ukui-session >/dev/null 2>&1; then
    if command -v startukui >/dev/null 2>&1; then
      SESSION_CMD=startukui
    else
      SESSION_CMD=startxfce4
    fi
  fi

  if command -v dbus-run-session >/dev/null 2>&1; then
    exec dbus-run-session -- "$SESSION_CMD"
  fi
  if command -v dbus-launch >/dev/null 2>&1; then
    exec dbus-launch --exit-with-session "$SESSION_CMD"
  fi
  exec "$SESSION_CMD"
) >/tmp/ukui.log 2>&1 &

exec socat "TCP-LISTEN:${CHROME_CDP_PORT},bind=0.0.0.0,fork,reuseaddr" "TCP:127.0.0.1:${CHROME_CDP_LOCAL_PORT}"
