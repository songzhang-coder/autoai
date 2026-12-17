#!/usr/bin/env bash
# 启动工作空间运行时与图形会话：Xvfb + XFCE，autoai-runtime 经 rc/2 远控通道提供画面、输入与剪贴板。
# 容器在独立 bridge 网络内：CDP 转发口监听 0.0.0.0，由网关以 127.0.0.1 端口映射访问。
set -euo pipefail

export HOME="${HOME:-/home/autoai}"
export TZ="${TZ:-Asia/Shanghai}"
export LANG="${LANG:-zh_CN.UTF-8}"
export LC_ALL="${LC_ALL:-zh_CN.UTF-8}"
export LANGUAGE="${LANGUAGE:-zh_CN:zh}"
# 中文出图唯一字体：PIL / 画图脚本用 $AUTOAI_CJK_FONT 或 `autoai-cjk-font`。
export AUTOAI_CJK_FONT="${AUTOAI_CJK_FONT:-/usr/share/fonts/truetype/autoai/CJKSans.ttc}"
# 虚拟桌面统一 1280x800。
GEOMETRY="${GEOMETRY:-1280x800}"
DISPLAY_NUM="${DISPLAY_NUM:-1}"
CHROME_CDP_PORT="${CHROME_CDP_PORT:-17080}"
# Chrome 只在容器回环监听该口（见 autoai-chrome）；socat 把 CHROME_CDP_PORT 转发进来。
CHROME_CDP_LOCAL_PORT=9222
export DISPLAY=":${DISPLAY_NUM}"

mkdir -p "$HOME/.config/autoai" "$HOME/Desktop" /tmp/.X11-unix
chmod 1777 /tmp/.X11-unix || true

# 持久化机器标识：runtime 据此计算稳定 deviceId；容器重建不换 id。
MACHINE_ID_FILE="$HOME/.config/autoai/machine-id"
if [ ! -s "$MACHINE_ID_FILE" ]; then
  if [ -r /etc/machine-id ] && [ -s /etc/machine-id ]; then
    tr -d '[:space:]' </etc/machine-id >"$MACHINE_ID_FILE"
  else
    (cat /proc/sys/kernel/random/uuid 2>/dev/null || openssl rand -hex 16) | tr -d '[:space:]-' >"$MACHINE_ID_FILE"
  fi
fi
chmod 644 "$MACHINE_ID_FILE"
# 镜像以 USER autoai 运行，/etc 通常不可写；写得进去就同步，写不进也不阻断启动。
# 持久化以 $HOME/.config/autoai/machine-id 为准（工作区卷挂载会保留）。
if cp "$MACHINE_ID_FILE" /etc/machine-id 2>/dev/null; then
  chmod 444 /etc/machine-id 2>/dev/null || true
fi

# 供网关 Browser* 与桌面启动器共用的 CDP 口。
printf '%s\n' "$CHROME_CDP_PORT" > "$HOME/.config/autoai/chrome-cdp-port"

# 有头 Chrome：固定 CDP；桌面图标 + Dock 钉住，Computer Use 一点即开、Browser* 可 attach。
CHROME_BIN=""
for cand in google-chrome-stable google-chrome chromium-browser chromium; do
  if command -v "$cand" >/dev/null 2>&1; then
    CHROME_BIN="$(command -v "$cand")"
    break
  fi
done
if [ -n "$CHROME_BIN" ]; then
  # 容器刚启动时不存在 Chrome 进程，工作区里的 profile 锁都是上一个容器留下的；
  # 锁里记着旧主机名，保留会让 Chrome 判定 profile 被别的机器占用而不开调试口。
  rm -f "$HOME/.chrome-profile/SingletonLock" "$HOME/.chrome-profile/SingletonCookie" "$HOME/.chrome-profile/SingletonSocket"
  CHROME_DESK_NAME="google-chrome-cdp.desktop"
  CHROME_DESK_PATH="$HOME/.local/share/applications/${CHROME_DESK_NAME}"
  mkdir -p "$HOME/.local/share/applications" "$HOME/Desktop"
  # 启动项正文：名称用 Google Chrome，便于 AX / ListApps 识别。
  cat > "$CHROME_DESK_PATH" <<DESK
[Desktop Entry]
Version=1.0
Type=Application
Name=Google Chrome
Comment=Cloud desktop browser (CDP :${CHROME_CDP_PORT})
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

  # http/https 默认走带 CDP 的 Chrome，避免 exo「Web Browser」开到无调试口实例。
  mkdir -p "$HOME/.config"
  cat > "$HOME/.config/mimeapps.list" <<MIME
[Default Applications]
text/html=${CHROME_DESK_NAME}
x-scheme-handler/http=${CHROME_DESK_NAME}
x-scheme-handler/https=${CHROME_DESK_NAME}
x-scheme-handler/about=${CHROME_DESK_NAME}
x-scheme-handler/unknown=${CHROME_DESK_NAME}
MIME
  mkdir -p "$HOME/.config/xfce4"
  printf '%s\n' "WebBrowser=google-chrome-cdp" > "$HOME/.config/xfce4/helpers.rc"

  # 把 Dock（panel-2）里原来的「Web Browser」换成 Google Chrome 启动项。
  PANEL_XML="$HOME/.config/xfce4/xfconf/xfce-perchannel-xml/xfce4-panel.xml"
  PANEL_DIR="$HOME/.config/xfce4/panel"
  mkdir -p "$HOME/.config/xfce4/xfconf/xfce-perchannel-xml" "$PANEL_DIR/launcher-19"
  if [ ! -f "$PANEL_XML" ] && [ -f /etc/xdg/xfce4/panel/default.xml ]; then
    cp /etc/xdg/xfce4/panel/default.xml "$PANEL_XML"
  fi
  LAUNCHER_ITEM="google-chrome-cdp.desktop"
  cp "$CHROME_DESK_PATH" "$PANEL_DIR/launcher-19/${LAUNCHER_ITEM}"
  if [ -f "$PANEL_XML" ]; then
    # plugin-19 默认是 Web Browser；items 改为我们的 desktop 文件名。
    sed -i 's#xfce4-web-browser\.desktop#google-chrome-cdp.desktop#g' "$PANEL_XML"
  fi
  # 已有会话：盘上其它 launcher 若仍是 exo WebBrowser，一并替换内容。
  for f in "$PANEL_DIR"/launcher-*/*.desktop; do
    [ -f "$f" ] || continue
    if grep -qE 'WebBrowser|xfce4-web-browser|org\.xfce\.webbrowser' "$f" 2>/dev/null; then
      cp "$CHROME_DESK_PATH" "$f"
    fi
  done
fi

rm -f "/tmp/.X${DISPLAY_NUM}-lock" "/tmp/.X11-unix/X${DISPLAY_NUM}" 2>/dev/null || true
Xvfb "$DISPLAY" -screen 0 "${GEOMETRY}x24" -nolisten tcp -ac >/tmp/xvfb.log 2>&1 &
for _ in $(seq 1 50); do
  [ -e "/tmp/.X11-unix/X${DISPLAY_NUM}" ] && break
  sleep 0.1
done

# 桌内 rootless Docker（不挂宿主 sock）；失败不阻断远控。
if [ "${AUTOAI_ROOTLESS_DOCKER:-1}" = "1" ] && [ -x /usr/local/bin/ensure-rootless-docker ]; then
  export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/tmp/xdg-runtime-autoai}"
  /usr/local/bin/ensure-rootless-docker >/tmp/rootless-docker-ensure.log 2>&1 || true
  if [ -S "${XDG_RUNTIME_DIR}/docker.sock" ]; then
    export DOCKER_HOST="unix://${XDG_RUNTIME_DIR}/docker.sock"
  fi
fi

# 工作空间数据面常驻：须在 Xvfb 就绪后启动，runtime 才能探测 DISPLAY 并上报 rc2。
(
  cd "$HOME"
  while true; do
    /usr/local/bin/autoai-runtime || true
    sleep 2
  done
) >>/tmp/autoai-runtime.log 2>&1 &

# 会话内挂中文 locale 与 fcitx5，终端/浏览器才能显示并输入中文。
(
  unset SESSION_MANAGER
  unset DBUS_SESSION_BUS_ADDRESS
  export XDG_SESSION_TYPE=x11
  export NO_AT_BRIDGE=0
  export GTK_MODULES="${GTK_MODULES:-}:gail:atk-bridge"
  # 无障碍总线：Computer Use AT-SPI 控件树依赖它。
  if [ -x /usr/libexec/at-spi-bus-launcher ]; then
    /usr/libexec/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
  elif [ -x /usr/lib/at-spi2-core/at-spi-bus-launcher ]; then
    /usr/lib/at-spi2-core/at-spi-bus-launcher --launch-immediately >/dev/null 2>&1 &
  fi
  fcitx5 -d --replace >/dev/null 2>&1 || true
  # 虚拟声卡：与用户侧 desktop-install 同名 AutoAI Speaker / AutoAI Mic。
  if [ -x /usr/local/bin/ensure-autoai-audio ]; then
    /usr/local/bin/ensure-autoai-audio >/tmp/autoai-audio-ensure.log 2>&1 || true
  fi
  # path 型 session bus（dbus-run-session）；与 ensure start-session 对齐。
  if command -v dbus-run-session >/dev/null 2>&1; then
    exec dbus-run-session -- startxfce4
  fi
  exec dbus-launch --exit-with-session startxfce4
) >/tmp/xfce.log 2>&1 &

# CDP 转发：网关经映射口访问，Host 头保持映射口，/json 返回的 ws 地址网关可直接拨通。
exec socat "TCP-LISTEN:${CHROME_CDP_PORT},bind=0.0.0.0,fork,reuseaddr" "TCP:127.0.0.1:${CHROME_CDP_LOCAL_PORT}"
