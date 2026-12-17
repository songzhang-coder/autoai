#!/usr/bin/env bash
# 以固定 CDP 口与工作区 profile 启动有头 Chrome：桌面图标、Dock 与网关 EnsureCDP 共用这一个入口。
# CDP 只绑容器回环 9222，由 entrypoint 的 socat 从映射口转发进来。
exec google-chrome-stable \
  --no-sandbox \
  --disable-dev-shm-usage \
  --no-first-run \
  --disable-fre \
  --no-default-browser-check \
  --remote-debugging-port=9222 \
  --remote-allow-origins='*' \
  --user-data-dir="${HOME}/.chrome-profile" \
  "$@"
