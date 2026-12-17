#!/usr/bin/env bash
# 动作 saveSettings 的 bash 实现（Android 终端），与 save_settings.py 结果一致：
# input.values 原样写入用户级环境。
set -euo pipefail
. "$(dirname "$0")/json.sh"

IFS= read -r request || true
input=$(json_value "$request" input) || input='{}'
values=$(json_value "$input" values) || values='{}'
[[ ${values:0:1} == '{' ]] || values='{}'
printf '{"v":1,"result":{"saved":true},"envPatch":{"user":%s}}\n' "$values"
