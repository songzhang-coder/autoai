# 用户级云桌面：XFCE + Xvfb，画面与输入经 autoai-runtime 的 rc/2 远控通道。构建请加 --network=host。
FROM ubuntu:22.04

ENV DEBIAN_FRONTEND=noninteractive \
    TZ=Asia/Shanghai \
    LANG=zh_CN.UTF-8 \
    LC_ALL=zh_CN.UTF-8 \
    LANGUAGE=zh_CN:zh \
    DISPLAY=:1 \
    GEOMETRY=1280x800 \
    HOME=/home/autoai \
    USER=autoai \
    GTK_IM_MODULE=fcitx \
    QT_IM_MODULE=fcitx \
    XMODIFIERS=@im=fcitx \
    AUTOAI_CJK_FONT=/usr/share/fonts/truetype/autoai/CJKSans.ttc

RUN apt-get update && apt-get install -y --no-install-recommends \
      tzdata \
      xfce4 xfce4-terminal dbus-x11 exo-utils \
      xvfb x11-xserver-utils \
      xdotool xclip imagemagick scrot \
      at-spi2-core libatk-adaptor \
      gir1.2-atspi-2.0 python3-gi \
      ca-certificates curl wget \
      locales \
      fonts-dejavu-core \
      fonts-noto-cjk \
      language-pack-zh-hans \
      fcitx5 fcitx5-chinese-addons fcitx5-frontend-gtk3 fcitx5-frontend-gtk4 \
      pulseaudio pulseaudio-utils \
      git openssh-client jq python3 \
    && ln -sf /usr/share/zoneinfo/Asia/Shanghai /etc/localtime \
    && echo Asia/Shanghai > /etc/timezone \
    && sed -i 's/^# *zh_CN.UTF-8 UTF-8/zh_CN.UTF-8 UTF-8/' /etc/locale.gen \
    && locale-gen zh_CN.UTF-8 \
    && update-locale LANG=zh_CN.UTF-8 LC_ALL=zh_CN.UTF-8 \
    && mkdir -p /usr/share/fonts/truetype/autoai \
    && ln -sfn /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc /usr/share/fonts/truetype/autoai/CJKSans.ttc \
    && printf '%s\n' '#!/bin/sh' 'echo "${AUTOAI_CJK_FONT:-/usr/share/fonts/truetype/autoai/CJKSans.ttc}"' > /usr/local/bin/autoai-cjk-font \
    && chmod 0755 /usr/local/bin/autoai-cjk-font \
    && printf '%s\n' \
      '<?xml version="1.0"?>' \
      '<!DOCTYPE fontconfig SYSTEM "fonts.dtd">' \
      '<fontconfig>' \
      '  <alias><family>sans-serif</family><prefer><family>Noto Sans CJK SC</family><family>Noto Sans CJK</family></prefer></alias>' \
      '  <match target="pattern">' \
      '    <test name="lang" compare="contains"><string>zh</string></test>' \
      '    <edit name="family" mode="prepend" binding="strong"><string>Noto Sans CJK SC</string></edit>' \
      '  </match>' \
      '</fontconfig>' > /etc/fonts/conf.d/59-autoai-cjk.conf \
    && fc-cache -f \
    && useradd -m -s /bin/bash autoai \
    && mkdir -p /home/autoai/.config/autoai /home/autoai/Desktop /workspace \
    && chown -R autoai:autoai /home/autoai /workspace \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# 有头 Chrome（CDP）；deb 安装避免 Ubuntu snap 桩。
RUN curl -fsSL -o /tmp/chrome.deb https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb \
    && apt-get update \
    && apt-get install -y --no-install-recommends /tmp/chrome.deb \
    && rm -f /tmp/chrome.deb \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# Bun 装到 /usr/local/bin：运行时 /home/autoai 被工作区挂载覆盖，只有系统目录里的工具对 Agent / 项目 hooks 可见。
RUN curl -fsSL -o /tmp/bun.zip https://github.com/oven-sh/bun/releases/latest/download/bun-linux-x64.zip \
    && python3 -m zipfile -e /tmp/bun.zip /tmp/bun \
    && install -m 0755 /tmp/bun/bun-linux-x64/bun /usr/local/bin/bun \
    && ln -sf /usr/local/bin/bun /usr/local/bin/bunx \
    && rm -rf /tmp/bun.zip /tmp/bun \
    && bun --version

# socat：把映射到宿主机的 CDP 口转发到只绑回环的 Chrome 调试口。
RUN apt-get update \
    && apt-get install -y --no-install-recommends socat \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

# Docker CLI + rootless 组件：不挂宿主 sock，桌内用 rootless DinD。
RUN curl -fsSL https://download.docker.com/linux/static/stable/x86_64/docker-26.1.3.tgz | tar -xz -C /tmp docker \
    && install -m 0755 /tmp/docker/docker /usr/local/bin/docker \
    && install -m 0755 /tmp/docker/dockerd /usr/local/bin/dockerd \
    && install -m 0755 /tmp/docker/containerd /usr/local/bin/containerd \
    && install -m 0755 /tmp/docker/containerd-shim-runc-v2 /usr/local/bin/containerd-shim-runc-v2 \
    && install -m 0755 /tmp/docker/runc /usr/local/bin/runc \
    && rm -rf /tmp/docker \
    && mkdir -p /usr/local/lib/docker/cli-plugins \
    && curl -fsSL -o /usr/local/lib/docker/cli-plugins/docker-buildx https://github.com/docker/buildx/releases/download/v0.17.1/buildx-v0.17.1.linux-amd64 \
    && curl -fsSL -o /usr/local/lib/docker/cli-plugins/docker-compose https://github.com/docker/compose/releases/download/v2.29.7/docker-compose-linux-x86_64 \
    && chmod 0755 /usr/local/lib/docker/cli-plugins/docker-buildx /usr/local/lib/docker/cli-plugins/docker-compose \
    && apt-get update \
    && apt-get install -y --no-install-recommends uidmap dbus-user-session fuse-overlayfs iptables slirp4netns \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/* \
    && docker --version

COPY entrypoint.sh /usr/local/bin/desktop-entrypoint.sh
COPY ensure-autoai-audio.sh /usr/local/bin/ensure-autoai-audio
COPY ensure-rootless-docker.sh /usr/local/bin/ensure-rootless-docker
COPY autoai_a11y.py /usr/local/bin/autoai-a11y.py
COPY autoai-chrome.sh /usr/local/bin/autoai-chrome
# 工作空间数据面：由 scripts/build-user-desktop.sh 编译 apps/runtime（--features headless）后放进构建上下文。
COPY autoai-runtime /usr/local/bin/autoai-runtime
RUN chmod +x /usr/local/bin/desktop-entrypoint.sh /usr/local/bin/ensure-autoai-audio /usr/local/bin/ensure-rootless-docker /usr/local/bin/autoai-a11y.py /usr/local/bin/autoai-chrome /usr/local/bin/autoai-runtime

USER autoai
WORKDIR /workspace
ENTRYPOINT ["/usr/local/bin/desktop-entrypoint.sh"]
