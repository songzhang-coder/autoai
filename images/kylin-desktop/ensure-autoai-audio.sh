#!/bin/sh
# 与 desktop-install PREFIX/bin/ensure-autoai-audio 同契约：AutoAI Speaker / AutoAI Mic。
# 优先 snd-aloop 硬件环回（会议等 ALSA 客户端能枚举）；Pulse 挂到这对卡。
# 无 aloop 时退回 Pulse null-sink（仅 Pulse/cpal 客户端可见）。
set -eu
uid="$(id -u)"
user="$(id -un)"
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/${uid}}"
mkdir -p "${XDG_RUNTIME_DIR}/pulse" "${HOME}/.config/pulse"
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
