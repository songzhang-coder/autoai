# 银河麒麟 V10 SP1 云桌面：根文件系统由 scripts/build-kylin-desktop.sh
# 从官方 ISO 的 casper/filesystem.squashfs 导入为 autoai/kylin-rootfs:v10-sp1。
# 本阶段只叠 AutoAI 运行时与启动脚本；构建请加 --network=host。
FROM autoai/kylin-rootfs:v10-sp1

ENV DEBIAN_FRONTEND=noninteractive \
    TZ=Asia/Shanghai \
    LANG=zh_CN.UTF-8 \
    LC_ALL=zh_CN.UTF-8 \
    LANGUAGE=zh_CN:zh \
    DISPLAY=:1 \
    GEOMETRY=1280x800 \
    HOME=/home/autoai \
    USER=autoai \
    XDG_CURRENT_DESKTOP=UKUI \
    DESKTOP_SESSION=ukui \
    AUTOAI_CJK_FONT=/usr/share/fonts/truetype/autoai/CJKSans.ttc

USER root

# ISO 内置源指向构建内网；换成官方可访问源后再装补丁包。
RUN printf '%s\n' \
      'deb http://archive.kylinos.cn/kylin/KYLIN-ALL 10.1 main restricted universe multiverse' \
      'deb http://archive.kylinos.cn/kylin/KYLIN-ALL 10.1-2203-hwe-updates main restricted universe multiverse' \
      > /etc/apt/sources.list \
 && rm -f /etc/apt/sources.list.d/* 2>/dev/null || true

# 容器用户与工作区挂载属主对齐 linuxhost（uid/gid 1000）。
RUN if id -u autoai >/dev/null 2>&1; then \
      usermod -u 1000 autoai 2>/dev/null || true; \
      groupmod -g 1000 autoai 2>/dev/null || true; \
    else \
      groupadd -g 1000 autoai 2>/dev/null || true; \
      useradd -m -u 1000 -g 1000 -s /bin/bash autoai; \
    fi \
 && mkdir -p /home/autoai/.config/autoai /home/autoai/Desktop /workspace \
 && chown -R 1000:1000 /home/autoai /workspace \
 && mkdir -p /usr/share/fonts/truetype/autoai \
 && if [ -f /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc ]; then \
      ln -sfn /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc /usr/share/fonts/truetype/autoai/CJKSans.ttc; \
    elif [ -f /usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc ]; then \
      ln -sfn /usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc /usr/share/fonts/truetype/autoai/CJKSans.ttc; \
    elif ls /usr/share/fonts/truetype/wqy/*.ttc >/dev/null 2>&1; then \
      ln -sfn "$(ls /usr/share/fonts/truetype/wqy/*.ttc | head -1)" /usr/share/fonts/truetype/autoai/CJKSans.ttc; \
    fi \
 && printf '%s\n' '#!/bin/sh' 'echo "${AUTOAI_CJK_FONT:-/usr/share/fonts/truetype/autoai/CJKSans.ttc}"' > /usr/local/bin/autoai-cjk-font \
 && chmod 0755 /usr/local/bin/autoai-cjk-font

# 补齐远控依赖（ISO 已含 Xvfb / UKUI / xdotool；主要补 socat、scrot、python3-gi）。
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      socat scrot xclip \
      python3-gi gir1.2-atspi-2.0 \
      ca-certificates curl wget \
 || apt-get install -y socat scrot xclip python3-gi ca-certificates curl wget \
 && apt-get clean \
 && rm -rf /var/lib/apt/lists/*

# 有头 Chrome（CDP）；装不上则保留系统自带浏览器，entrypoint 会探测。
RUN set -e; \
    if command -v google-chrome-stable >/dev/null 2>&1 || command -v google-chrome >/dev/null 2>&1; then \
      echo "chrome already present"; \
    else \
      curl -fsSL -o /tmp/chrome.deb https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb \
        && apt-get update \
        && (apt-get install -y --no-install-recommends /tmp/chrome.deb || (dpkg -i /tmp/chrome.deb && apt-get install -fy)) \
        && rm -f /tmp/chrome.deb \
        && apt-get clean \
        && rm -rf /var/lib/apt/lists/* || true; \
    fi

# 机器标识：dbus 与 UKUI 读 /etc/machine-id；空文件会让系统总线相关组件反复失败。
RUN rm -f /etc/machine-id \
 && od -An -N16 -tx1 /dev/urandom | tr -d ' \n' > /etc/machine-id \
 && echo >> /etc/machine-id \
 && mkdir -p /var/lib/dbus \
 && ln -sf /etc/machine-id /var/lib/dbus/machine-id \
 && chmod 0644 /etc/machine-id

# 锁屏：远控接入，不需要本机锁屏。关掉锁屏自启与锁屏相关默认值，避免 ukui-screensaver-backend 循环拉起锁屏对话框。
RUN sed -i 's/^Type=Application$/Type=Application\nHidden=true/' /etc/xdg/autostart/ukui-screensaver.desktop \
 && printf '%s\n' \
      '[org.ukui.screensaver]' \
      'lock-enabled=false' \
      'idle-lock-enabled=false' \
      'idle-activation-enabled=false' \
      'sleep-activation-enabled=false' \
      > /usr/share/glib-2.0/schemas/90-autoai-kylin-desktop.gschema.override \
 && glib-compile-schemas /usr/share/glib-2.0/schemas

COPY entrypoint.sh /usr/local/bin/desktop-entrypoint.sh
COPY ensure-autoai-audio.sh /usr/local/bin/ensure-autoai-audio
COPY autoai_a11y.py /usr/local/bin/autoai-a11y.py
COPY autoai-chrome.sh /usr/local/bin/autoai-chrome
COPY autoai-runtime /usr/local/bin/autoai-runtime
RUN chmod +x /usr/local/bin/desktop-entrypoint.sh /usr/local/bin/ensure-autoai-audio \
      /usr/local/bin/autoai-a11y.py /usr/local/bin/autoai-chrome /usr/local/bin/autoai-runtime

USER autoai
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/desktop-entrypoint.sh"]
