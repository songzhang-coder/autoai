#!/bin/sh
# 容器入口：补一个稳定机器标识，然后执行原 CMD。
#
# autoai-runtime 用机器标识（/etc/machine-id）算出稳定的 deviceId；精简镜像里没有
# systemd，/etc/machine-id 通常不存在，runtime 会以「缺少机器标识」启动失败，
# 导致「添加本机」流程在容器内走不通。这里在启动时按容器补齐：
#   - 没挂载 /etc/machine-id 时，用容器内核 UUID 生成一个（同容器重启保持不变）；
#   - 非 root 用户写不进去时只打印 WARN，不影响网关启动。
if [ ! -s /etc/machine-id ]; then
  machine_id="$(cat /proc/sys/kernel/random/uuid 2>/dev/null || true)"
  if [ -z "$machine_id" ]; then
    machine_id="$(hostname 2>/dev/null || echo autobot-container)"
  fi
  if printf '%s\n' "$machine_id" > /etc/machine-id 2>/dev/null; then
    if [ ! -s /var/lib/dbus/machine-id ]; then
      mkdir -p /var/lib/dbus 2>/dev/null || true
      cp /etc/machine-id /var/lib/dbus/machine-id 2>/dev/null || true
    fi
  else
    echo "WARN  无法写入 /etc/machine-id（非 root？），容器内“添加本机”将缺少机器标识；可挂载一个 machine-id 后重试。" >&2
  fi
fi

exec "$@"
