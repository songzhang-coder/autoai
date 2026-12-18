package desktop

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"autoai/agent/internal/access"
	"autoai/agent/internal/auth"
	"autoai/agent/internal/common/httpx"
)

// registerUserDeviceRoutes 用户自建 runtime 设备与安装/下载面。
func (m *Module) registerUserDeviceRoutes(mux *http.ServeMux) {
	access.Handle(m.ctx, mux, "/api/runtime/devices", access.Kinds(access.Web), m.handleUserDevices)
	access.Handle(m.ctx, mux, "/api/runtime/devices/", access.Kinds(access.Web), m.handleUserDeviceByID)
	access.Handle(m.ctx, mux, "/api/runtime/devices/ssh", access.Kinds(access.Web), m.handleUserDeviceSSH)
	access.HandlePublic(mux, "/api/runtime/install.sh", m.handleInstallSH)
	access.HandlePublic(mux, "/api/runtime/install.ps1", m.handleInstallPS1)
	access.HandlePublic(mux, "/api/runtime/download", m.handleRuntimeDownload)
	access.HandlePublic(mux, "/api/runtime/version", m.handleRuntimeVersion)
}

// handleUserDevices GET 列表 / POST 创建本机设备并返回安装命令。
func (m *Module) handleUserDevices(w http.ResponseWriter, r *http.Request) {
	userID, err := auth.ResolveWebUser(r)
	if err != nil || strings.TrimSpace(userID) == "" {
		httpx.Error(w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	if m.mgr == nil {
		httpx.Error(w, http.StatusInternalServerError, errors.New("runtime manager is required"))
		return
	}
	switch r.Method {
	case http.MethodGet:
		rows, err := m.mgr.ListUserDevices(userID)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, err)
			return
		}
		items := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			items = append(items, userDevicePublicMap(userID, row, auth.PublicOrigin(r), false))
		}
		httpx.Success(w, map[string]any{"devices": items})
	case http.MethodPost:
		var body struct {
			Label  string `json:"label"`
			OSHint string `json:"osHint"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		rec, err := m.mgr.CreateUserDevice(userID, body.Label, body.OSHint)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, err)
			return
		}
		httpx.Success(w, userDevicePublicMap(userID, rec, auth.PublicOrigin(r), true))
	default:
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
	}
}

// handleUserDeviceSSH POST 添加 SSH 主机：签发设备并返回安装命令（用户在目标机自行执行，不代存密钥）。
func (m *Module) handleUserDeviceSSH(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	userID, err := auth.ResolveWebUser(r)
	if err != nil || strings.TrimSpace(userID) == "" {
		httpx.Error(w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	if m.mgr == nil {
		httpx.Error(w, http.StatusInternalServerError, errors.New("runtime manager is required"))
		return
	}
	var body struct {
		Label  string `json:"label"`
		OSHint string `json:"osHint"`
		Host   string `json:"host"`
		Port   int    `json:"port"`
		User   string `json:"user"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	rec, err := m.mgr.CreateUserDeviceSSH(userID, body.Label, body.OSHint, body.Host, body.Port, body.User)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	httpx.Success(w, userDevicePublicMap(userID, rec, auth.PublicOrigin(r), true))
}

// handleUserDeviceByID DELETE 吊销；POST .../provision 重新下发安装命令（不代跑 SSH）。
func (m *Module) handleUserDeviceByID(w http.ResponseWriter, r *http.Request) {
	userID, err := auth.ResolveWebUser(r)
	if err != nil || strings.TrimSpace(userID) == "" {
		httpx.Error(w, http.StatusUnauthorized, errors.New("unauthorized"))
		return
	}
	if m.mgr == nil {
		httpx.Error(w, http.StatusInternalServerError, errors.New("runtime manager is required"))
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/runtime/devices/"), "/")
	if rest == "" || rest == "ssh" {
		httpx.Error(w, http.StatusNotFound, errors.New("not found"))
		return
	}
	parts := strings.Split(rest, "/")
	deviceID := parts[0]
	if len(parts) == 2 && parts[1] == "provision" && r.Method == http.MethodPost {
		rec, err := m.mgr.GetUserDevice(userID, deviceID)
		if err != nil {
			status := http.StatusNotFound
			if !errors.Is(err, errUserDeviceNotFound) {
				status = http.StatusBadRequest
			}
			httpx.Error(w, status, err)
			return
		}
		httpx.Success(w, userDevicePublicMap(userID, rec, auth.PublicOrigin(r), true))
		return
	}
	if len(parts) != 1 || r.Method != http.MethodDelete {
		httpx.Error(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	if err := m.mgr.DeleteUserDevice(userID, deviceID); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errUserDeviceNotFound) {
			status = http.StatusNotFound
		}
		httpx.Error(w, status, err)
		return
	}
	httpx.Success(w, map[string]any{"ok": true})
}

func userDevicePublicMap(userID string, rec UserDeviceRecord, origin string, includeToken bool) map[string]any {
	cmds := InstallCommands(origin, userID, rec.Token)
	out := map[string]any{
		"label":       rec.Label,
		"osHint":      rec.OSHint,
		"createdAt":   rec.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		"installCmd":  InstallCommand(origin, userID, rec.Token, rec.OSHint),
		"installCmds": cmds,
		"hasSSH":      rec.SSHHost != "",
		"sshHost":     rec.SSHHost,
		"sshPort":     rec.SSHPort,
		"sshUser":     rec.SSHUser,
	}
	if id := strings.TrimSpace(rec.DeviceID); id != "" && !IsEnrollDeviceID(id) {
		out["deviceId"] = id
	}
	if includeToken {
		out["token"] = rec.Token
	}
	return out
}

// resolveInstallPeer 用 query token+userId 定位设备；安装脚本公开，凭令牌自证。
func (m *Module) resolveInstallPeer(r *http.Request) (userID string, rec UserDeviceRecord, err error) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		return "", UserDeviceRecord{}, errors.New("token is required")
	}
	if m.mgr == nil || m.mgr.userDevices == nil {
		return "", UserDeviceRecord{}, errors.New("runtime manager unavailable")
	}
	// 安装脚本不带 Cookie；扫用户目录成本高，要求 query 带 userId（页面生成的命令会带上）。
	userID = strings.TrimSpace(r.URL.Query().Get("userId"))
	if userID == "" {
		return "", UserDeviceRecord{}, errors.New("userId is required")
	}
	rec, err = m.mgr.GetUserDeviceByToken(userID, token)
	if err != nil {
		return "", UserDeviceRecord{}, err
	}
	return userID, rec, nil
}

func (m *Module) handleInstallSH(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, rec, err := m.resolveInstallPeer(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	origin := auth.PublicOrigin(r)
	wsURL := runtimeWSURL(origin, userID)
	script := renderInstallSH(origin, wsURL, rec.Token)
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, script)
}

func (m *Module) handleInstallPS1(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, rec, err := m.resolveInstallPeer(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	origin := auth.PublicOrigin(r)
	wsURL := runtimeWSURL(origin, userID)
	script := renderInstallPS1(origin, wsURL, rec.Token)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, script)
}

func (m *Module) handleRuntimeDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// 下载可用令牌或登录 Cookie；令牌路径便于 install 脚本拉取。
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token != "" {
		if _, _, err := m.resolveInstallPeer(r); err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
	} else {
		if _, err := auth.ResolveWebUser(r); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	osName := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("os")))
	arch := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("arch")))
	path, err := m.mgr.RuntimeArtifactPath(osName, arch)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename=\"autoai-runtime\"")
	w.Header().Set("Cache-Control", "no-store")
	if man, ok := LoadRuntimeManifest(path); ok {
		if man.Version != "" {
			w.Header().Set("X-AutoAI-Runtime-Version", man.Version)
		}
		if man.SHA256 != "" {
			w.Header().Set("X-AutoAI-Runtime-SHA256", man.SHA256)
		}
	}
	http.ServeFile(w, r, path)
}

// handleRuntimeVersion 返回网关期望的 runtime 版本（优先 sidecar semver；无清单时回落 mtime/size）。
func (m *Module) handleRuntimeVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	osName := strings.TrimSpace(r.URL.Query().Get("os"))
	arch := strings.TrimSpace(r.URL.Query().Get("arch"))
	out := map[string]any{"ok": true, "clientKind": "autoai-runtime", "version": ""}
	if m.mgr != nil && osName != "" && arch != "" {
		if path, man, st, err := m.mgr.RuntimeLatestFor(osName, arch); err == nil {
			out["artifact"] = filepath.Base(path)
			out["size"] = st.Size()
			out["mtime"] = st.ModTime().UTC().Format(time.RFC3339)
			if man.Version != "" {
				out["version"] = man.Version
			}
			if man.SHA256 != "" {
				out["sha256"] = man.SHA256
			}
			if man.PublishedAt != "" {
				out["publishedAt"] = man.PublishedAt
			} else if man.Size > 0 {
				out["size"] = man.Size
			}
		}
	}
	// 扁平 JSON（勿套 data）：runtime 自更新按顶层 version/sha256 解析；旧客户端不能先升版再修解析。
	httpx.JSON(w, http.StatusOK, out)
}

func runtimeWSURL(origin, userID string) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	u := strings.Replace(origin, "https://", "wss://", 1)
	u = strings.Replace(u, "http://", "ws://", 1)
	return fmt.Sprintf("%s/ws/device?userId=%s", u, userID)
}

// RuntimeArtifactPath 解析制品路径：autoai-runtime-{os}-{arch}[.exe]。
func (m *Manager) RuntimeArtifactPath(osName, arch string) (string, error) {
	osName, arch, err := normalizeRuntimePlatform(osName, arch)
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(m.artifactsDir)
	if dir == "" {
		return "", errors.New("runtime artifacts directory not configured")
	}
	name := "autoai-runtime-" + osName + "-" + arch
	if osName == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		return "", fmt.Errorf("runtime binary not found for %s/%s (place %s under %s)", osName, arch, name, dir)
	}
	return path, nil
}

func normalizeRuntimePlatform(osName, arch string) (string, string, error) {
	osName = strings.ToLower(strings.TrimSpace(osName))
	arch = strings.ToLower(strings.TrimSpace(arch))
	switch osName {
	case "darwin", "macos", "mac":
		osName = "darwin"
	case "linux":
		osName = "linux"
	case "android":
		osName = "android"
	case "windows", "win32", "win":
		osName = "windows"
	default:
		return "", "", fmt.Errorf("unsupported os: %s", osName)
	}
	switch arch {
	case "amd64", "x86_64", "x64":
		arch = "x64"
	case "arm64", "aarch64":
		arch = "arm64"
	default:
		return "", "", fmt.Errorf("unsupported arch: %s", arch)
	}
	return osName, arch, nil
}

func renderInstallSH(origin, wsURL, token string) string {
	return fmt.Sprintf(`#!/usr/bin/env bash
# autoai-runtime installer
#
# Options (pass through bash, e.g. curl -kfsSL ".../install.sh?..." | bash -s -- --no-restart):
#   --no-restart    Linux/Android/macOS: install the binary and config only; do not stop or restart the runtime.
#   --dry-run       Print detected OS/arch and target paths, then exit without downloading or writing anything.
#   --config PATH   Use PATH as the config file instead of ~/.autoai/config.json (must match the
#                   AUTOAI_CONFIG of the runtime process you want this install to manage).
#
# Warning: without --no-restart, the installer stops the old runtime only when it belongs to this
# install (pidfile with a process whose AUTOAI_CONFIG matches this config file, or on macOS a
# process running this app bundle path with matching AUTOAI_CONFIG / a LaunchAgent plist pointing
# at this config file), then starts a new one. It never runs a global "systemctl --user stop",
# "launchctl bootout" for a different config, or a broad "pkill"/Stop-Process by process name
# against unrelated autoai-runtime processes. Existing config/binary files (and the macOS app
# bundle) are backed up as *.bak.<timestamp> before being overwritten.
set -euo pipefail
NO_RESTART=""
DRY_RUN=""
CONFIG_PATH=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --no-restart) NO_RESTART=1 ;;
    --dry-run) DRY_RUN=1 ;;
    --config)
      if [ "$#" -lt 2 ]; then
        echo "autoai-runtime: --config requires a path" >&2
        exit 2
      fi
      CONFIG_PATH="$2"
      shift
      ;;
    --config=*) CONFIG_PATH="${1#--config=}" ;;
    -h|--help)
      echo "Usage: install.sh [--no-restart] [--dry-run] [--config PATH]"
      echo "  --no-restart  install binary/config only; do not stop or restart the old runtime (Linux/Android/macOS)"
      echo "  --dry-run     print detected OS/arch and target paths; change nothing"
      echo "  --config PATH config file path (default: ~/.autoai/config.json)"
      echo "Note: without --no-restart this script stops the old runtime matching this config and starts a new one."
      exit 0
      ;;
    *) echo "autoai-runtime: unknown option $1" >&2; exit 2 ;;
  esac
  shift
done
ORIGIN=%q
WS_URL=%q
TOKEN=%q
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
# Termux 的 uname -s 是 Linux；用 uname -o / TERMUX_VERSION / getprop 认 Android。
UNAME_O="$(uname -o 2>/dev/null | tr '[:upper:]' '[:lower:]')"
if [ "$UNAME_O" = "android" ] || [ -n "${TERMUX_VERSION:-}" ] || [ -x /system/bin/getprop ]; then
  OS_NAME=android
else
  case "$OS" in
    darwin) OS_NAME=darwin ;;
    linux) OS_NAME=linux ;;
    *) echo "autoai-runtime: unsupported OS $OS" >&2; exit 1 ;;
  esac
fi
case "$ARCH" in
  x86_64|amd64) ARCH_NAME=x64 ;;
  arm64|aarch64) ARCH_NAME=arm64 ;;
  *) echo "autoai-runtime: unsupported arch $ARCH" >&2; exit 1 ;;
esac
DIR="${HOME}/.autoai"
CONFIG_FILE="${CONFIG_PATH:-${DIR}/config.json}"
if [ "${CONFIG_FILE}" = "${DIR}/config.json" ]; then
  PID_FILE="${DIR}/runtime.pid"
else
  PID_FILE="${CONFIG_FILE}.pid"
fi
case "$OS_NAME" in
  darwin) TARGET_BIN="/Applications/AutoAI Runtime.app/Contents/MacOS/autoai-runtime" ;;
  *) TARGET_BIN="${DIR}/bin/autoai-runtime" ;;
esac
if [ -n "${DRY_RUN}" ]; then
  echo "autoai-runtime: dry-run: detected ${OS_NAME}-${ARCH_NAME}"
  echo "autoai-runtime: dry-run: config would be written to ${CONFIG_FILE} (existing file backed up to *.bak.<timestamp>)"
  echo "autoai-runtime: dry-run: binary would be installed to ${TARGET_BIN} (existing binary backed up)"
  if [ -n "${NO_RESTART}" ]; then
    echo "autoai-runtime: dry-run: --no-restart is set; existing runtime would not be stopped or restarted"
  else
    echo "autoai-runtime: dry-run: existing runtime matching this config/pidfile would be stopped and restarted"
  fi
  echo "autoai-runtime: dry-run: no files were written and no processes were touched"
  exit 0
fi
mkdir -p "${DIR}" "$(dirname "${CONFIG_FILE}")"
# Linux 本机听说依赖 ALSA：安装脚本装好 libasound，再下二进制。
if [ "$OS_NAME" = "linux" ]; then
  # 预检 glibc（Linux 制品基线 GLIBC_2.34，如 Ubuntu 22.04+/Debian 12+/RHEL 9+）；
  # 低于 2.34 或无法检测到 glibc 时不下载：低版本直接报错退出，检测不到则放行。
  GLIBC_VER=""
  if command -v getconf >/dev/null 2>&1; then
    GLIBC_VER="$(getconf GNU_LIBC_VERSION 2>/dev/null | awk '{print $2}' | head -1 || true)"
  fi
  if [ -z "${GLIBC_VER}" ] && command -v ldd >/dev/null 2>&1; then
    GLIBC_VER="$(ldd --version 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+' | head -1 || true)"
  fi
  if [ -n "${GLIBC_VER}" ]; then
    GLIBC_MAJOR="$(echo "${GLIBC_VER}" | cut -d. -f1)"
    GLIBC_MINOR="$(echo "${GLIBC_VER}" | cut -d. -f2)"
    case "${GLIBC_MAJOR}" in ''|*[!0-9]*) GLIBC_MAJOR=0 ;; esac
    case "${GLIBC_MINOR}" in ''|*[!0-9]*) GLIBC_MINOR=0 ;; esac
    if [ "${GLIBC_MAJOR}" -lt 2 ] || { [ "${GLIBC_MAJOR}" -eq 2 ] && [ "${GLIBC_MINOR}" -lt 34 ]; }; then
      echo "autoai-runtime: unsupported glibc ${GLIBC_VER}: Linux runtime requires GLIBC_2.34 or newer (for example Ubuntu 22.04+, Debian 12+, RHEL 9+); CentOS 7 (glibc 2.17) is not supported yet." >&2
      exit 1
    fi
  fi
  # 普通用户的 PATH 通常不含 /sbin，ldconfig 找不到时不能据此认为缺 libasound。
  HAVE_ASOUND=""
  for LDCONFIG in "$(command -v ldconfig 2>/dev/null)" /sbin/ldconfig /usr/sbin/ldconfig; do
    if [ -n "${LDCONFIG}" ] && [ -x "${LDCONFIG}" ] && "${LDCONFIG}" -p 2>/dev/null | grep -q 'libasound\.so\.2'; then
      HAVE_ASOUND=1
      break
    fi
  done
  if [ -z "${HAVE_ASOUND}" ]; then
    for LIB in /lib/libasound.so.2 /usr/lib/libasound.so.2 /lib64/libasound.so.2 /usr/lib64/libasound.so.2 /lib/*/libasound.so.2 /usr/lib/*/libasound.so.2; do
      if [ -e "${LIB}" ]; then
        HAVE_ASOUND=1
        break
      fi
    done
  fi
  if [ -z "${HAVE_ASOUND}" ]; then
    echo "autoai-runtime: installing ALSA (libasound) for audio…"
    if command -v apt-get >/dev/null 2>&1; then
      sudo apt-get update -qq
      sudo apt-get install -y -qq libasound2t64 2>/dev/null || sudo apt-get install -y -qq libasound2
    elif command -v dnf >/dev/null 2>&1; then
      sudo dnf install -y alsa-lib
    elif command -v yum >/dev/null 2>&1; then
      sudo yum install -y alsa-lib
    elif command -v pacman >/dev/null 2>&1; then
      sudo pacman -Sy --noconfirm alsa-lib
    elif command -v zypper >/dev/null 2>&1; then
      sudo zypper install -y alsa
    else
      echo "autoai-runtime: 请先安装 libasound.so.2（包名多为 libasound2 / alsa-lib）" >&2
      exit 1
    fi
  fi
fi
echo "autoai-runtime: downloading ${OS_NAME}-${ARCH_NAME}…"
USER_ID="$(printf %%s "${WS_URL}" | sed -n 's/.*userId=//p')"
# 不用 -f：-f 会丢掉网关的错误响应体，制品缺失时用户只看到 curl 的 404 一行。
CURL=(curl -sSL)
# 自签证书网关：探测失败则改用 -k
if ! curl -fsSIL "${ORIGIN}/api/runtime/version" >/dev/null 2>&1; then
  CURL=(curl -ksSL)
fi
TMP_BIN="$(mktemp)"
CURL_CODE=0
HTTP_CODE="$("${CURL[@]}" -w '%%{http_code}' "${ORIGIN}/api/runtime/download?os=${OS_NAME}&arch=${ARCH_NAME}&token=${TOKEN}&userId=${USER_ID}" -o "${TMP_BIN}")" || CURL_CODE=$?
if [ "${CURL_CODE}" -ne 0 ] || [ "${HTTP_CODE}" != "200" ]; then
  DETAIL=""
  if [ -s "${TMP_BIN}" ] && [ "$(wc -c < "${TMP_BIN}")" -lt 4096 ] && ! grep -q '[^[:print:][:space:]]' "${TMP_BIN}" 2>/dev/null; then
    DETAIL="$(tr -d '\r' < "${TMP_BIN}" | head -c 1000)"
  fi
  if [ -n "${DETAIL}" ]; then
    echo "autoai-runtime: download failed (HTTP ${HTTP_CODE}): ${DETAIL}" >&2
  else
    echo "autoai-runtime: download failed (HTTP ${HTTP_CODE}, curl exit ${CURL_CODE})" >&2
  fi
  rm -f "${TMP_BIN}"
  exit 1
fi
chmod +x "${TMP_BIN}"
if command -v xattr >/dev/null 2>&1; then
  xattr -d com.apple.quarantine "${TMP_BIN}" 2>/dev/null || true
fi
VER="$("${CURL[@]}" "${ORIGIN}/api/runtime/version?os=${OS_NAME}&arch=${ARCH_NAME}" 2>/dev/null | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -1)"
VER="${VER:-0.0.0}"
TS="$(date +%%Y%%m%%d-%%H%%M%%S)"
backup_file() {
  local target="$1"
  if [ -f "${target}" ]; then
    local bak="${target}.bak.${TS}"
    cp -p "${target}" "${bak}" 2>/dev/null || cp "${target}" "${bak}"
    echo "autoai-runtime: backed up ${target} -> ${bak}"
  fi
}
# 只停止本安装 pidfile 记录、且 AUTOAI_CONFIG 指向本配置的旧进程；不用全局 pkill/systemctl stop。
stop_pidfile_runtime() {
  [ -f "${PID_FILE}" ] || return 0
  OLD_PID="$(cat "${PID_FILE}" 2>/dev/null || true)"
  case "${OLD_PID}" in
    ''|*[!0-9]*)
      echo "autoai-runtime: ignoring invalid pidfile ${PID_FILE}"
      rm -f "${PID_FILE}"
      return 0
      ;;
  esac
  if ! kill -0 "${OLD_PID}" 2>/dev/null; then
    rm -f "${PID_FILE}"
    return 0
  fi
  CMDLINE=""
  if [ -r "/proc/${OLD_PID}/cmdline" ]; then
    CMDLINE="$(tr '\0' ' ' < "/proc/${OLD_PID}/cmdline" 2>/dev/null || true)"
  fi
  if [ -n "${CMDLINE}" ] && ! printf '%%s' " ${CMDLINE} " | grep -q 'autoai-runtime'; then
    echo "autoai-runtime: pid ${OLD_PID} in ${PID_FILE} is not autoai-runtime; leaving it running"
    rm -f "${PID_FILE}"
    return 0
  fi
  OWNER_CONFIG=""
  if [ -r "/proc/${OLD_PID}/environ" ]; then
    OWNER_CONFIG="$(tr '\0' '\n' < "/proc/${OLD_PID}/environ" 2>/dev/null | sed -n 's/^AUTOAI_CONFIG=//p' | head -1)"
  fi
  if [ -n "${OWNER_CONFIG}" ] && [ "${OWNER_CONFIG}" != "${CONFIG_FILE}" ]; then
    echo "autoai-runtime: pid ${OLD_PID} belongs to AUTOAI_CONFIG=${OWNER_CONFIG}; leaving it running"
    return 0
  fi
  echo "autoai-runtime: stopping previous runtime pid ${OLD_PID} (config ${OWNER_CONFIG:-unknown})"
  kill "${OLD_PID}" 2>/dev/null || true
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    kill -0 "${OLD_PID}" 2>/dev/null || break
    sleep 0.2
  done
  if kill -0 "${OLD_PID}" 2>/dev/null; then
    echo "autoai-runtime: previous pid ${OLD_PID} did not exit; leaving it alone (no broad pkill)" >&2
  fi
  rm -f "${PID_FILE}"
}
# 启动后等待约 3 秒校验进程仍存活（nohup 回退路径）。
wait_pid_alive() {
  local pid="$1" i state
  case "${pid}" in ''|*[!0-9]*) return 1 ;; esac
  for i in 1 2 3 4 5 6; do
    sleep 0.5
    kill -0 "${pid}" 2>/dev/null || return 1
    if [ -r "/proc/${pid}/stat" ]; then
      state="$(awk '{print $3}' "/proc/${pid}/stat" 2>/dev/null || true)"
      [ "${state}" = "Z" ] && return 1
    fi
  done
  kill -0 "${pid}" 2>/dev/null
}
# systemd 启动后校验 unit 处于 active；失败由调用方打印日志并 exit 非 0。
wait_systemd_active() {
  local i
  for i in 1 2 3 4 5 6 7 8 9 10; do
    if systemctl --user is-active --quiet autoai-runtime.service 2>/dev/null; then
      return 0
    fi
    sleep 0.2
  done
  return 1
}
# 启动失败时输出 runtime.log 尾部摘要；不得在失败路径打印 started / installing done。
show_runtime_log_tail() {
  if [ -f "${DIR}/runtime.log" ]; then
    echo "autoai-runtime: runtime.log tail:" >&2
    tail -n 20 "${DIR}/runtime.log" >&2 || true
  else
    echo "autoai-runtime: runtime.log not found at ${DIR}/runtime.log" >&2
  fi
}
# macOS：备份旧 .app 包，避免覆盖后无法回滚。
backup_dir() {
  local target="$1" dest_dir bak
  if [ -d "${target}" ]; then
    dest_dir="${DIR}/backups"
    mkdir -p "${dest_dir}"
    bak="${dest_dir}/$(basename "${target}").bak.${TS}"
    cp -R "${target}" "${bak}" 2>/dev/null || true
    echo "autoai-runtime: backed up ${target} -> ${bak}"
  fi
}
# macOS：只停「本 install 的 app 路径 + AUTOAI_CONFIG 指向本配置」的旧进程；不用全局 pkill/launchctl bootout。
stop_own_app_runtime() {
  local target_bin="${APP}/Contents/MacOS/autoai-runtime" pids pid exe envdump
  pids="$(pgrep -f "${target_bin}" 2>/dev/null || true)"
  [ -n "${pids}" ] || return 0
  for pid in ${pids}; do
    exe="$(ps -o comm= -p "${pid}" 2>/dev/null || true)"
    case "${exe}" in
      "${target_bin}") ;;
      *)
        echo "autoai-runtime: leaving pid ${pid} running (path ${exe:-unknown} is not ${target_bin})"
        continue
        ;;
    esac
    envdump="$(ps eww -p "${pid}" 2>/dev/null || true)"
    case "${envdump}" in
      *AUTOAI_CONFIG=*)
        if ! printf '%%s' "${envdump}" | grep -Fq "AUTOAI_CONFIG=${CONFIG_FILE}"; then
          echo "autoai-runtime: leaving pid ${pid} running (different AUTOAI_CONFIG)"
          continue
        fi
        ;;
    esac
    echo "autoai-runtime: stopping previous AutoAI Runtime pid ${pid} (config ${CONFIG_FILE})"
    kill "${pid}" 2>/dev/null || true
  done
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    pgrep -f "${target_bin}" >/dev/null 2>&1 || break
    sleep 0.2
  done
}
# 已有 systemd user unit 若指向别的配置，拒绝覆盖，避免破坏同机其它 runtime。
if [ "$OS_NAME" = "linux" ] && [ -z "${NO_RESTART}" ]; then
  UNIT_CHECK="${HOME}/.config/systemd/user/autoai-runtime.service"
  if [ -f "${UNIT_CHECK}" ] && ! grep -Fq "AUTOAI_CONFIG=${CONFIG_FILE}" "${UNIT_CHECK}"; then
    echo "autoai-runtime: ${UNIT_CHECK} is configured for a different runtime; refusing to overwrite it. Pass --config with that path or remove the unit manually." >&2
    exit 1
  fi
fi
backup_file "${CONFIG_FILE}"
TMP_CONF="$(mktemp "${CONFIG_FILE}.tmp.XXXXXX")"
cat > "${TMP_CONF}" <<EOF
{
  "url": "${WS_URL}",
  "token": "${TOKEN}",
  "workspaceRoot": "${HOME}"
}
EOF
chmod 600 "${TMP_CONF}"
mv -f "${TMP_CONF}" "${CONFIG_FILE}"
if [ "$(uname -s)" = "Darwin" ]; then
  # 装到 /Applications，TCC 列表更稳定；~/.autoai 只放配置
  APP="/Applications/AutoAI Runtime.app"
  PLIST="${HOME}/Library/LaunchAgents/com.autoai.runtime.plist"
  CONFIG_MATCHES_PLIST=""
  if [ -f "${PLIST}" ]; then
    if grep -Fq "AUTOAI_CONFIG" "${PLIST}" 2>/dev/null && grep -Fq "<string>${CONFIG_FILE}</string>" "${PLIST}" 2>/dev/null; then
      CONFIG_MATCHES_PLIST=1
    fi
  fi
  if [ -n "${NO_RESTART}" ]; then
    echo "autoai-runtime: --no-restart: app bundle and config will be updated; existing runtime/LaunchAgent not stopped or restarted"
  else
    if [ -f "${PLIST}" ] && [ -z "${CONFIG_MATCHES_PLIST}" ]; then
      echo "autoai-runtime: ${PLIST} is configured for a different runtime; refusing to overwrite it. Pass --config with that path or remove the plist manually." >&2
      exit 1
    fi
    # 仅停本 app 路径且 AUTOAI_CONFIG 匹配本配置的进程；不按进程名全局 pkill。
    stop_own_app_runtime
    if [ -n "${CONFIG_MATCHES_PLIST}" ]; then
      launchctl bootout "gui/$(id -u)/com.autoai.runtime" 2>/dev/null || true
    fi
    sleep 0.4
  fi
  # 覆盖 .app 前先备份旧包（带时间戳，放在 ~/.autoai/backups）。
  backup_dir "${APP}"
  backup_dir "${DIR}/AutoAI Runtime.app"
  rm -rf "${APP}" "${DIR}/AutoAI Runtime.app"
  mkdir -p "${APP}/Contents/MacOS"
  mv -f "${TMP_BIN}" "${APP}/Contents/MacOS/autoai-runtime"
  chmod +x "${APP}/Contents/MacOS/autoai-runtime"
  cat > "${APP}/Contents/Info.plist" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>com.autoai.runtime</string>
  <key>CFBundleName</key><string>autoai-runtime</string>
  <key>CFBundleDisplayName</key><string>AutoAI Runtime</string>
  <key>CFBundleExecutable</key><string>autoai-runtime</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleVersion</key><string>${VER}</string>
  <key>CFBundleShortVersionString</key><string>${VER}</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSScreenCaptureUsageDescription</key>
  <string>远控需要录制屏幕画面</string>
  <key>NSAppleEventsUsageDescription</key>
  <string>远控需要辅助功能权限以操作本机</string>
</dict></plist>
PL
  BIN="${APP}/Contents/MacOS/autoai-runtime"
  if command -v codesign >/dev/null 2>&1; then
    codesign --force --deep --sign - --identifier com.autoai.runtime "${APP}" 2>/dev/null || true
  fi
  LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
  if [ -x "${LSREGISTER}" ]; then
    "${LSREGISTER}" -f "${APP}" 2>/dev/null || true
  fi
  # 经 open 启 .app（勿用 open -W：CLI .app 会立刻退出导致等不到）；引导读 /dev/tty
  pause() { read -r -p "$1" _ </dev/tty || true; }
  run_app() {
    open -n "${APP}" --args "$@" >/dev/null 2>&1 || true
  }
  wait_status() {
    local kind="$1" i
    for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20 21 22 23 24 25 26 27 28 29 30 31 32 33 34 35 36 37 38 39 40; do
      if [ -f "${DIR}/rc-status-${kind}" ]; then
        return 0
      fi
      sleep 0.1
    done
    return 1
  }
  check_perm() {
    # $1=ax|screen  必须经 open 检测（直接跑二进制会误用「终端/Cursor」的授权）
    local kind="$1"
    if [ -z "${NO_RESTART}" ]; then
      stop_own_app_runtime
    fi
    sleep 0.5
    rm -f "${DIR}/rc-status-${kind}"
    run_app "--check-rc-${kind}"
    wait_status "${kind}" || true
    [ "$(cat "${DIR}/rc-status-${kind}" 2>/dev/null || true)" = ok ]
  }
  guide_perm() {
    # $1=标题 $2=grant flag $3=ax|screen $4=设置路径说明 $5=tccutil service
    local title="$1" grant="$2" kind="$3" where="$4" tcc="$5"
    echo ""
    echo "======== ${title} ========"
    echo "将弹出系统授权框：点「打开系统设置」，进入 ${where}。"
    echo "请只操作「AutoAI Runtime」（路径应类似 /Applications/AutoAI Runtime.app）。"
    echo "列表没有时：点左下角「+」，选中该 App 添加后再打开开关。"
    echo "有多个同名项：旧的先删掉或全部打开；不要选「终端」或 Cursor。"
    echo "开关显示已开仍失败：先关掉再打开一次，然后回到这里按回车。"
    pause "准备好后按回车开始… "
    # 清掉本 Bundle 旧账，避免「开关开着但 API 仍拒绝」
    tccutil reset "${tcc}" com.autoai.runtime 2>/dev/null || true
    sleep 0.3
    # 只拉起系统授权框；用户在框内点「打开系统设置」进入对应页
    run_app "${grant}"
    sleep 1
    local i
    for i in 1 2 3 4 5 6 7 8 9 10 11 12; do
      if check_perm "${kind}"; then
        echo "✓ ${title} 已就绪"
        return 0
      fi
      echo "当前检测结果：$(cat "${DIR}/rc-status-${kind}" 2>/dev/null || echo 无)（须为 ok）"
      pause "尚未检测到授权，处理完后按回车再检测… "
    done
    echo "⚠ ${title} 仍未就绪，先继续安装；远控相关能力可能不可用。"
  }
  echo "autoai-runtime: 远控授权共 2 步，将逐项引导"
  guide_perm "第 1/2 步：辅助功能" "--grant-rc-ax" "ax" "隐私与安全性 → 辅助功能" "Accessibility"
  guide_perm "第 2/2 步：屏幕录制" "--grant-rc-screen" "screen" "隐私与安全性 → 屏幕录制" "ScreenCapture"
  mkdir -p "$(dirname "$PLIST")"
  if [ -n "${NO_RESTART}" ] && [ -f "${PLIST}" ] && [ -z "${CONFIG_MATCHES_PLIST}" ]; then
    echo "autoai-runtime: ${PLIST} belongs to a different config; --no-restart skips updating it. Pass --config with that path or remove the plist manually." >&2
    exit 1
  fi
  cat > "$PLIST" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>com.autoai.runtime</string>
  <key>ProgramArguments</key><array>
    <string>${BIN}</string>
  </array>
  <key>EnvironmentVariables</key><dict>
    <key>AUTOAI_CONFIG</key><string>${CONFIG_FILE}</string>
    <key>HOME</key><string>${HOME}</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>${DIR}/runtime.log</string>
  <key>StandardErrorPath</key><string>${DIR}/runtime.log</string>
</dict></plist>
PL
  if [ -n "${NO_RESTART}" ]; then
    echo "autoai-runtime: --no-restart: LaunchAgent plist updated; existing runtime not stopped or restarted"
  else
    launchctl bootout "gui/$(id -u)/com.autoai.runtime" 2>/dev/null || true
    launchctl bootstrap "gui/$(id -u)" "$PLIST" 2>/dev/null || launchctl load -w "$PLIST"
    echo "autoai-runtime: LaunchAgent loaded"
  fi
elif [ "$OS_NAME" = "android" ]; then
  mkdir -p "${DIR}/bin"
  BIN="${DIR}/bin/autoai-runtime"
  backup_file "${BIN}"
  if [ -z "${NO_RESTART}" ]; then
    stop_pidfile_runtime
  fi
  mv -f "${TMP_BIN}" "${BIN}"
  chmod +x "${BIN}"
  PREFIX_BIN=""
  if [ -n "${PREFIX:-}" ]; then
    PREFIX_BIN="${PREFIX}/bin:"
  fi
  BOOT="${HOME}/.termux/boot"
  mkdir -p "${BOOT}"
  cat > "${BOOT}/autoai-runtime" <<BOOTSH
#!/data/data/com.termux/files/usr/bin/sh
command -v termux-wake-lock >/dev/null && termux-wake-lock
exec env AUTOAI_CONFIG="${CONFIG_FILE}" HOME="${HOME}" PREFIX="${PREFIX:-}" PATH="${PREFIX_BIN}${PATH}" "${BIN}" >>"${DIR}/runtime.log" 2>&1
BOOTSH
  chmod +x "${BOOT}/autoai-runtime"
  if [ -n "${NO_RESTART}" ]; then
    echo "autoai-runtime: --no-restart: binary and config updated; existing runtime not restarted"
  else
    if command -v termux-wake-lock >/dev/null 2>&1; then
      termux-wake-lock
    fi
    nohup env AUTOAI_CONFIG="${CONFIG_FILE}" HOME="${HOME}" PREFIX="${PREFIX:-}" PATH="${PREFIX_BIN}${PATH}" "${BIN}" >>"${DIR}/runtime.log" 2>&1 &
    echo $! > "${PID_FILE}"
    echo "autoai-runtime: started"
  fi
else
  mkdir -p "${DIR}/bin"
  BIN="${DIR}/bin/autoai-runtime"
  backup_file "${BIN}"
  mv -f "${TMP_BIN}" "${BIN}"
  chmod +x "${BIN}"
  if [ -n "${NO_RESTART}" ]; then
    echo "autoai-runtime: --no-restart: binary and config updated; existing runtime not stopped or restarted"
    echo "autoai-runtime: restart it manually to load the new binary (for example: systemctl --user restart autoai-runtime.service)"
  else
    # 停掉本安装的旧常驻，确保加载新二进制（仅按 pidfile 精确停止，不做全局 stop/pkill）
    stop_pidfile_runtime
    sleep 0.4
    UNIT="${HOME}/.config/systemd/user/autoai-runtime.service"
    mkdir -p "$(dirname "$UNIT")"
    UID_NUM="$(id -u)"
    DISPLAY_ENV=""
    UNSET_ENV="UnsetEnvironment=DISPLAY SSH_CONNECTION SSH_TTY"
    case "${DISPLAY:-}" in
      :[0-9]*|unix:*)
        DISPLAY_ENV="Environment=DISPLAY=${DISPLAY}"
        UNSET_ENV="UnsetEnvironment=SSH_CONNECTION SSH_TTY"
        ;;
    esac
    cat > "$UNIT" <<UN
[Unit]
Description=autoai runtime
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=${BIN}
Environment=AUTOAI_CONFIG=${CONFIG_FILE}
Environment=HOME=${HOME}
Environment=XDG_RUNTIME_DIR=/run/user/${UID_NUM}
${DISPLAY_ENV}
${UNSET_ENV}
Restart=always
RestartSec=3
StandardOutput=append:${DIR}/runtime.log
StandardError=append:${DIR}/runtime.log

[Install]
WantedBy=default.target
UN
    export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/${UID_NUM}}"
    run_with_timeout() {
      if command -v timeout >/dev/null 2>&1; then
        timeout 5 "$@"
      else
        "$@"
      fi
    }
    # 仅在存在可用的 user systemd 会话时才尝试 enable-linger；无 D-Bus/polkit 的机器
    # （如 CentOS 7）跳过 linger，避免交互式密码提示阻塞，直接走下方 nohup 回退。
    USER_SYSTEMD_OK=""
    if [ -S "${XDG_RUNTIME_DIR}/systemd/private" ]; then
      LINGER_STATUS="$(run_with_timeout loginctl show-user "${UID_NUM}" -p Linger </dev/null 2>/dev/null || true)"
      case "${LINGER_STATUS}" in
        *Linger=yes*) USER_SYSTEMD_OK=1 ;;
        *Linger=no*)
          run_with_timeout loginctl enable-linger "${UID_NUM}" </dev/null >/dev/null 2>&1 || \
            run_with_timeout loginctl enable-linger "$(id -un)" </dev/null >/dev/null 2>&1 || true
          LINGER_STATUS="$(run_with_timeout loginctl show-user "${UID_NUM}" -p Linger </dev/null 2>/dev/null || true)"
          case "${LINGER_STATUS}" in
            *Linger=yes*) USER_SYSTEMD_OK=1 ;;
          esac
          ;;
      esac
    fi
    for _ in 1 2 3 4 5 6 7 8 9 10; do
      [ -S "${XDG_RUNTIME_DIR}/systemd/private" ] && break
      sleep 0.2
    done
    started=""
    if [ -n "${USER_SYSTEMD_OK}" ]; then
      systemctl --user daemon-reload 2>/dev/null || true
      if systemctl --user enable autoai-runtime.service 2>/dev/null; then
        systemctl --user restart autoai-runtime.service 2>/dev/null || systemctl --user start autoai-runtime.service 2>/dev/null || true
        if wait_systemd_active; then
          started=systemd
        else
          echo "autoai-runtime: systemd user unit failed to become active" >&2
          show_runtime_log_tail
          exit 1
        fi
      fi
    fi
    if [ -z "${started}" ]; then
      if [ -n "${USER_SYSTEMD_OK}" ]; then
        run_with_timeout systemctl --user disable --now autoai-runtime.service </dev/null >/dev/null 2>&1 || true
      fi
      nohup env DISPLAY= AUTOAI_CONFIG="${CONFIG_FILE}" HOME="${HOME}" "${BIN}" >>"${DIR}/runtime.log" 2>&1 &
      NEW_PID=$!
      echo "${NEW_PID}" > "${PID_FILE}"
      if ! wait_pid_alive "${NEW_PID}"; then
        echo "autoai-runtime: failed to start runtime (pid ${NEW_PID} exited); see ${DIR}/runtime.log" >&2
        rm -f "${PID_FILE}"
        show_runtime_log_tail
        exit 1
      fi
    fi
    echo "autoai-runtime: started"
  fi
fi
if [ -n "${NO_RESTART}" ]; then
  echo "autoai-runtime: installing done (--no-restart) — restart the existing runtime to load the new binary/config"
else
  echo "autoai-runtime: installing done — the machine should now appear online in the work environment list in the browser"
fi
`, origin, wsURL, token)
}

func renderInstallPS1(origin, wsURL, token string) string {
	// ASCII only；不用 @"..."@（curl|iex 会弄坏 here-string 终止符）。
	return fmt.Sprintf(`param(
  [switch]$NoRestart,
  [switch]$DryRun,
  [string]$ConfigPath = ""
)
$ErrorActionPreference = "Stop"
$Origin = %q
$WsUrl = %q
$Token = %q
$Arch = if ($env:PROCESSOR_ARCHITECTURE -match "ARM") { "arm64" } else { "x64" }
$Dir = Join-Path $env:LOCALAPPDATA "autoai"
$BinDir = Join-Path $Dir "bin"
$Bin = Join-Path $BinDir "autoai-runtime.exe"
$DefaultConfigPath = Join-Path $Dir "config.json"
if ([string]::IsNullOrWhiteSpace($ConfigPath)) { $ConfigPath = $DefaultConfigPath }
if ($ConfigPath -eq $DefaultConfigPath) {
  $PidFile = Join-Path $Dir "runtime.pid"
} else {
  $PidFile = "$ConfigPath.pid"
}
if ($DryRun) {
  Write-Host "autoai-runtime: dry-run: detected windows-$Arch"
  Write-Host "autoai-runtime: dry-run: config would be written to $ConfigPath (existing file backed up to *.bak.<timestamp>)"
  Write-Host "autoai-runtime: dry-run: binary would be installed to $Bin (existing binary backed up)"
  if ($NoRestart) {
    Write-Host "autoai-runtime: dry-run: -NoRestart is set; existing runtime would not be stopped or restarted"
  } else {
    Write-Host "autoai-runtime: dry-run: runtime pid in $PidFile matching $Bin would be stopped and restarted"
  }
  Write-Host "autoai-runtime: dry-run: no files were written and no processes were touched"
  exit 0
}
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
$expectedBin = [System.IO.Path]::GetFullPath($Bin)
function Backup-File([string]$Path) {
  if (Test-Path -LiteralPath $Path) {
    $Bak = "$Path.bak.$Ts"
    Copy-Item -Force -LiteralPath $Path -Destination $Bak
    Write-Host "autoai-runtime: backed up $Path -> $Bak"
  }
}
function Stop-OwnRuntime {
  # Only stop the pid recorded in this config's pidfile, and only if that process is our binary.
  # Never use Get-Process -Name autoai-runtime | Stop-Process (global stop of other configs).
  if (-not (Test-Path -LiteralPath $PidFile)) { return }
  $oldPidText = (Get-Content -LiteralPath $PidFile -ErrorAction SilentlyContinue | Select-Object -First 1)
  $oldPid = 0
  if (-not [int]::TryParse(("$oldPidText").Trim(), [ref]$oldPid)) {
    Write-Host "autoai-runtime: ignoring invalid pidfile $PidFile"
    Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
    return
  }
  $proc = Get-Process -Id $oldPid -ErrorAction SilentlyContinue
  if (-not $proc) {
    Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
    return
  }
  $procPath = ""
  try { $procPath = [System.IO.Path]::GetFullPath($proc.Path) } catch { $procPath = "" }
  if ($procPath -ne $expectedBin) {
    Write-Host "autoai-runtime: pid $oldPid in $PidFile is $procPath (not $expectedBin); leaving it running"
    Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
    return
  }
  Write-Host "autoai-runtime: stopping previous runtime pid $oldPid (config $ConfigPath)"
  Stop-Process -Id $oldPid -Force -ErrorAction SilentlyContinue
  Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $PidFile
}
$userId = ([Uri]$WsUrl).Query.TrimStart("?") -split "&" | Where-Object { $_ -like "userId=*" } | ForEach-Object { $_.Substring(7) }
$Uri = "$Origin/api/runtime/download?os=windows&arch=$Arch&token=$Token&userId=$userId"
Write-Host "autoai-runtime: downloading windows-$Arch..."
$startup = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs\Startup\autoai-runtime.cmd"
$Tmp = Join-Path $BinDir "autoai-runtime.exe.new"
Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $Tmp
# No -f: with -f curl drops the error body, so a missing runtime binary only ended in "download failed: bad size".
# Without -f the gateway error text (for example "runtime binary not found for windows/x64") is saved and printed below.
curl.exe -ksSL $Uri -o $Tmp
$CurlCode = $LASTEXITCODE
if (-not (Test-Path -LiteralPath $Tmp) -or ((Get-Item -LiteralPath $Tmp).Length -lt 1000000)) {
  if (Test-Path -LiteralPath $Tmp) {
    $Bytes = [System.IO.File]::ReadAllBytes($Tmp)
    if ($Bytes.Length -gt 0 -and $Bytes.Length -lt 4096 -and -not ($Bytes -contains 0)) {
      $Detail = [System.Text.Encoding]::UTF8.GetString($Bytes).Trim()
      if ($Detail) { Write-Host "autoai-runtime: download failed: $Detail" }
    }
  }
  if ($CurlCode -ne 0) { Write-Host "autoai-runtime: curl exit code $CurlCode" }
  throw "download failed: bad size"
}
$Ts = Get-Date -Format "yyyyMMdd-HHmmss"
if ($NoRestart) {
  Write-Host "autoai-runtime: -NoRestart: binary and config will be updated; existing runtime not stopped or restarted"
} else {
  Stop-OwnRuntime
  Start-Sleep -Seconds 1
}
Backup-File $ConfigPath
Backup-File $Bin
Move-Item -Force -LiteralPath $Tmp -Destination $Bin
# No BOM: PowerShell 5.1 UTF8 with BOM makes the runtime fail to parse config.json
$json = [ordered]@{ url = $WsUrl; token = $Token; workspaceRoot = $env:USERPROFILE } | ConvertTo-Json
[System.IO.File]::WriteAllText($ConfigPath, $json, [System.Text.UTF8Encoding]::new($false))
$wrapper = Join-Path $Dir "run.cmd"
Set-Content -Path $wrapper -Encoding ASCII -Value @('@echo off', "set AUTOAI_CONFIG=$ConfigPath", "set HOME=$env:USERPROFILE", ('"' + $Bin + '"'))
try { Copy-Item -Force $wrapper $startup } catch { Write-Host "autoai-runtime: startup shortcut skipped" }
if ($NoRestart) {
  Write-Host "autoai-runtime: installing done (-NoRestart) - restart the existing runtime to load the new binary/config"
  exit 0
}
$env:AUTOAI_CONFIG = $ConfigPath
$env:HOME = $env:USERPROFILE
$OutLog = Join-Path $Dir "runtime.out.log"
$ErrLog = Join-Path $Dir "runtime.err.log"
Remove-Item -Force -ErrorAction SilentlyContinue $OutLog, $ErrLog
$StartParams = @{
  FilePath = $Bin
  WorkingDirectory = $Dir
  WindowStyle = "Hidden"
  RedirectStandardOutput = $OutLog
  RedirectStandardError = $ErrLog
  PassThru = $true
}
$Proc = Start-Process @StartParams
Set-Content -LiteralPath $PidFile -Encoding ASCII -Value $Proc.Id
Start-Sleep -Seconds 2
if (-not (Get-Process -Id $Proc.Id -ErrorAction SilentlyContinue)) {
  Write-Host "autoai-runtime: process exited; err log:"
  if (Test-Path -LiteralPath $ErrLog) { Get-Content -LiteralPath $ErrLog -Encoding UTF8 }
  throw "autoai-runtime failed to stay running"
}
Write-Host "autoai-runtime: installing done - binary $((Get-Item -LiteralPath $Bin).Length) bytes (pid $($Proc.Id))"
if (Test-Path -LiteralPath $ErrLog) { Get-Content -LiteralPath $ErrLog -Encoding UTF8 -ErrorAction SilentlyContinue | Select-Object -First 5 }
`, origin, wsURL, token)
}
