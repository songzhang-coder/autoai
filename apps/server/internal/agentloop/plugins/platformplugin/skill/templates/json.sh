#!/usr/bin/env bash
# 动作脚本的 bash JSON 工具（Android 终端只有 bash）。source 本文件后使用：
#   json_value OBJ KEY   打印对象 OBJ 顶层键 KEY 的原始 JSON 值；键不存在时返回 1
#   json_field OBJ KEY   打印顶层字符串字段还原后的原文（键不存在或非字符串时打印空串）
#   json_items ARR       逐行打印数组 ARR 的顶层元素（原始 JSON，每行一个）
#   json_string RAW      把 JSON 字符串字面量（含两端引号）还原成原文
#   json_quote TEXT      把原文写成 JSON 字符串字面量（含两端引号）
# 输入是平台发来的紧凑 JSON（字符串里的换行已转义）。

# 打印从下标 $2 起的一个 JSON 值结束后的下标。
json_skip() {
  local s=$1 i=$2 n=${#1} c depth=0 in_str=0 esc=0
  c=${s:i:1}
  if [[ $c == '"' ]]; then
    i=$((i + 1))
    while (( i < n )); do
      c=${s:i:1}
      if (( esc )); then
        esc=0
      elif [[ $c == '\' ]]; then
        esc=1
      elif [[ $c == '"' ]]; then
        echo $((i + 1))
        return 0
      fi
      i=$((i + 1))
    done
    echo "$n"
    return 0
  fi
  if [[ $c == '{' || $c == '[' ]]; then
    while (( i < n )); do
      c=${s:i:1}
      if (( in_str )); then
        if (( esc )); then
          esc=0
        elif [[ $c == '\' ]]; then
          esc=1
        elif [[ $c == '"' ]]; then
          in_str=0
        fi
      else
        case $c in
          '"') in_str=1 ;;
          '{' | '[') depth=$((depth + 1)) ;;
          '}' | ']')
            depth=$((depth - 1))
            if (( depth == 0 )); then
              echo $((i + 1))
              return 0
            fi
            ;;
        esac
      fi
      i=$((i + 1))
    done
    echo "$n"
    return 0
  fi
  while (( i < n )); do
    c=${s:i:1}
    [[ $c == ',' || $c == '}' || $c == ']' || $c == ' ' ]] && break
    i=$((i + 1))
  done
  echo "$i"
}

json_value() {
  local s=$1 key=$2 n=${#1} i=0 c kend vend k
  while (( i < n )) && [[ ${s:i:1} != '{' ]]; do i=$((i + 1)); done
  i=$((i + 1))
  while (( i < n )); do
    c=${s:i:1}
    if [[ $c == '"' ]]; then
      kend=$(json_skip "$s" "$i")
      k=$(json_string "${s:i:kend-i}")
      i=$kend
      while (( i < n )) && [[ ${s:i:1} != ':' ]]; do i=$((i + 1)); done
      i=$((i + 1))
      while (( i < n )) && [[ ${s:i:1} == ' ' ]]; do i=$((i + 1)); done
      vend=$(json_skip "$s" "$i")
      if [[ $k == "$key" ]]; then
        printf '%s' "${s:i:vend-i}"
        return 0
      fi
      i=$vend
    elif [[ $c == '}' ]]; then
      return 1
    else
      i=$((i + 1))
    fi
  done
  return 1
}

json_field() {
  local raw
  raw=$(json_value "$1" "$2") || raw=""
  if [[ ${raw:0:1} == '"' ]]; then
    json_string "$raw"
  fi
}

json_items() {
  local s=$1 n=${#1} i=0 c vend
  while (( i < n )) && [[ ${s:i:1} != '[' ]]; do i=$((i + 1)); done
  i=$((i + 1))
  while (( i < n )); do
    c=${s:i:1}
    case $c in
      ']') return 0 ;;
      ',' | ' ') i=$((i + 1)) ;;
      *)
        vend=$(json_skip "$s" "$i")
        printf '%s\n' "${s:i:vend-i}"
        i=$vend
        ;;
    esac
  done
}

json_string() {
  local s=${1:1:${#1}-2} out="" i=0 c n
  n=${#s}
  while (( i < n )); do
    c=${s:i:1}
    if [[ $c == '\' ]]; then
      i=$((i + 1))
      c=${s:i:1}
      case $c in
        n) out+=$'\n' ;;
        r) out+=$'\r' ;;
        t) out+=$'\t' ;;
        b) out+=$'\b' ;;
        f) out+=$'\f' ;;
        u)
          out+=$(printf "\\u${s:i+1:4}")
          i=$((i + 4))
          ;;
        *) out+=$c ;;
      esac
    else
      out+=$c
    fi
    i=$((i + 1))
  done
  printf '%s' "$out"
}

json_quote() {
  local s=$1 out="" i=0 c n
  n=${#s}
  while (( i < n )); do
    c=${s:i:1}
    case $c in
      \\) out+='\\' ;;
      \") out+='\"' ;;
      $'\n') out+='\n' ;;
      $'\r') out+='\r' ;;
      $'\t') out+='\t' ;;
      *) out+=$c ;;
    esac
    i=$((i + 1))
  done
  printf '"%s"' "$out"
}
