#!/usr/bin/env bash
# 一键更新测试环境：本地构建 → 推送 →（改 Go 时）用密码 sudo 重启 autoai → 体检。
#
# 用法:
#   bash scripts/deploy-test.sh                # 全量（前端目录 + 网关）
#   bash scripts/deploy-test.sh --only web     # 只改了前端：rsync，不重启
#   bash scripts/deploy-test.sh --only go      # 只改了 Go：重编译网关并重启
#   bash scripts/deploy-test.sh --dry-run      # 只本地构建，不推送
#   bash scripts/deploy-test.sh --set-password # 交互式把密码写进 scripts/deploy-pass
#
# 密码来源（按优先级）:
#   1) 环境变量 DEPLOY_PASSWORD
#   2) scripts/deploy-pass（已 gitignore，推荐；兼容旧的 scripts/.deploy-pass）
#   3) 下面的 DEPLOY_PASSWORD 变量（直接写在这里也行，但会随仓库走，谨慎）
#   4) 都没配时，终端里交互输入一次
set -euo pipefail

# ============ 配置 ============

# 直接写在脚本里的密码：把下一行改成 DEPLOY_PASSWORD='你的密码' 即可（留空则读 scripts/.deploy-pass）
DEPLOY_PASSWORD="${DEPLOY_PASSWORD:-}"

PLACEHOLDER='在此填写登录密码'
# 主机和账号由调用方提供，脚本不带默认目标。
SSH_HOST="${DEPLOY_SSH_HOST:-${DEPLOY_HOST:-}}"
WEB_HOST="${DEPLOY_WEB_HOST:-$SSH_HOST}"
SERVICE="${DEPLOY_SERVICE:-autoai.service}"

# ============ 参数 ============

ONLY="all"
DRY_RUN=0
while [ $# -gt 0 ]; do
  case "$1" in
    --only)
      ONLY="${2:-all}"
      shift 2
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    --set-password)
      SET_PASSWORD=1
      shift
      ;;
    -h | --help)
      sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *)
      echo "error: 未知参数 $1（可用 --only go|web|all、--dry-run、--set-password）" >&2
      exit 1
      ;;
  esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
PASS_FILE="$SCRIPT_DIR/deploy-pass"
LEGACY_PASS_FILE="$SCRIPT_DIR/.deploy-pass"

# 真正推送前必须知道推到哪台机器、用哪个账号。干跑只做本地构建。
if [ "${SET_PASSWORD:-0}" -ne 1 ] && [ "$DRY_RUN" -eq 0 ] && { [ -z "$SSH_HOST" ] || [ -z "${DEPLOY_USER:-}" ]; }; then
  echo "error: 设置 DEPLOY_HOST（或 DEPLOY_SSH_HOST）和 DEPLOY_USER。仓库不内置测试机。" >&2
  exit 1
fi
export DEPLOY_HOST="$SSH_HOST"

# ============ 取密码 ============

read_password_file() {
  [ -f "$1" ] || return 0
  grep -v '^[[:space:]]*#' "$1" |
    grep -v '^[[:space:]]*$' |
    grep -v -F -x "$PLACEHOLDER" |
    head -n1 | tr -d '\r' || true
}

if [ -z "$DEPLOY_PASSWORD" ]; then
  DEPLOY_PASSWORD="$(read_password_file "$PASS_FILE")"
fi
if [ -z "$DEPLOY_PASSWORD" ]; then
  DEPLOY_PASSWORD="$(read_password_file "$LEGACY_PASS_FILE")"
fi

if [ "${SET_PASSWORD:-0}" -eq 1 ]; then
  printf '测试机 %s 的登录密码: ' "$SSH_HOST"
  read -r -s DEPLOY_PASSWORD
  echo ""
  if [ -z "$DEPLOY_PASSWORD" ]; then
    echo "✗ 密码为空，未写入" >&2
    exit 1
  fi
  printf '# 测试机登录密码（本文件已被 .gitignore 忽略）\n%s\n' "$DEPLOY_PASSWORD" >"$PASS_FILE"
  chmod 600 "$PASS_FILE"
  echo "✓ 已写入 ${PASS_FILE}（权限 600）"
  exit 0
fi

# 只推前端时不需要 sudo 密码；改 Go / 全量才需要重启。
NEED_RESTART=1
[ "$ONLY" = "web" ] && NEED_RESTART=0

if [ "$DRY_RUN" -eq 0 ] && [ "$NEED_RESTART" -eq 1 ] && { [ -z "$DEPLOY_PASSWORD" ] || [ "$DEPLOY_PASSWORD" = "$PLACEHOLDER" ]; }; then
  if [ -t 0 ]; then
    printf '测试机 %s 的登录密码（直接回车可跳过）: ' "$SSH_HOST"
    read -r -s DEPLOY_PASSWORD
    echo ""
  fi
fi

if [ "$DRY_RUN" -eq 0 ] && [ "$NEED_RESTART" -eq 1 ] && { [ -z "$DEPLOY_PASSWORD" ] || [ "$DEPLOY_PASSWORD" = "$PLACEHOLDER" ]; }; then
  echo "✗ 没有拿到测试机登录密码。三选一：" >&2
  echo "  1) 把密码写进 ${PASS_FILE}（替换占位行，或另起一行；文件已在 .gitignore 里）" >&2
  echo "  2) 终端执行一次： bash scripts/deploy-test.sh --set-password" >&2
  echo "  3) 运行时带上： DEPLOY_PASSWORD='你的密码' bash scripts/deploy-test.sh" >&2
  exit 1
fi

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "更新测试环境"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "构建范围: $ONLY"
echo "目标主机: $SSH_HOST"
echo "Dry-run:  $([ "$DRY_RUN" -eq 1 ] && echo yes || echo no)"
echo ""

# ============ 第一步：构建 + 推送（复用 scripts/deploy.ts） ============

cd "$ROOT"
DEPLOY_ARGS=(--only "$ONLY" --no-restart)
[ "$DRY_RUN" -eq 1 ] && DEPLOY_ARGS+=(--dry-run)
bun run deploy -- "${DEPLOY_ARGS[@]}"

if [ "$DRY_RUN" -eq 1 ]; then
  echo ""
  echo "✓ Dry-run 完成（未重启服务）"
  exit 0
fi

# 只推前端：deploy.ts 已体检，这里不再重启。
if [ "$NEED_RESTART" -eq 0 ]; then
  echo ""
  echo "✓ 前端已更新（未重启网关）"
  echo "  访问 https://$WEB_HOST 或 http://$WEB_HOST:8765"
  exit 0
fi

# ============ 第二步：带密码重启服务 ============

echo ""
echo "→ 重启 ${SERVICE}（sudo -S，密码走 stdin）"
BEFORE="$(ssh "$SSH_HOST" "systemctl show -p ActiveEnterTimestamp --value $SERVICE" 2>/dev/null || true)"

if ! printf '%s\n' "$DEPLOY_PASSWORD" | ssh "$SSH_HOST" "sudo -S -p '' systemctl restart $SERVICE"; then
  echo "" >&2
  echo "✗ 重启失败：密码不对，或该账号没有 sudo 权限。" >&2
  echo "  二进制已经推上去了，改好密码后重跑本脚本即可。" >&2
  exit 1
fi
echo "✓ 重启指令已执行"

# ============ 第三步：体检 ============

echo ""
echo "→ 体检"
for i in 1 2 3 4 5 6 7 8 9 10; do
  ACTIVE="$(ssh "$SSH_HOST" "systemctl is-active $SERVICE" 2>/dev/null || true)"
  [ "$ACTIVE" = "active" ] || {
    sleep 1
    continue
  }
  AFTER="$(ssh "$SSH_HOST" "systemctl show -p ActiveEnterTimestamp --value $SERVICE" 2>/dev/null || true)"
  [ -n "$AFTER" ] && [ "$AFTER" != "$BEFORE" ] && break
  sleep 1
done

AFTER="$(ssh "$SSH_HOST" "systemctl show -p ActiveEnterTimestamp --value $SERVICE" 2>/dev/null || true)"
CODE="$(curl -sk -o /dev/null -w '%{http_code}' "https://$WEB_HOST/healthz" || true)"

echo "  systemd:  ${ACTIVE:-unknown}"
echo "  启动时间: ${AFTER:-unknown}（更新前：${BEFORE:-unknown}）"
echo "  /healthz: ${CODE:-no answer}"

if [ "$ACTIVE" != "active" ] || [ "$CODE" != "200" ]; then
  echo ""
  echo "✗ 体检未通过，看日志：" >&2
  echo "  ssh $SSH_HOST 'journalctl -u $SERVICE -n 80 --no-pager'" >&2
  exit 1
fi

echo ""
echo "✓ 测试环境已更新"
echo "  访问 https://$WEB_HOST 或 http://$WEB_HOST:8765"
