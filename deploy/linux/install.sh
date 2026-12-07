#!/usr/bin/env bash
set -euo pipefail

REPO="Trasperioooooon/MineDeck"
SERVICE_NAME="minedeck.service"
UNIT_PATH="/etc/systemd/system/${SERVICE_NAME}"
DATA_DIR="/var/lib/minedeck"
BIN_DIR="${DATA_DIR}/bin"
WRITABLE_BIN="${BIN_DIR}/minedeck"
PUBLIC_BIN="/usr/local/bin/minedeck"
SERVICE_USER="minedeck"
SERVICE_GROUP="minedeck"

MODE="install"
READONLY_BIN=0
TARGET_VERSION=""
LOCAL_ARCHIVE=""
EXPECTED_SHA256=""

usage() {
  cat <<'EOF'
MineDeck Linux 服务安装脚本

用法:
  sudo bash install.sh [选项]

选项:
  --version <标签>     从官方发布下载指定版本安装（如 v3.3.1）并核验 SHA-256
  --archive <压缩包>   从本地 minedeck-linux-<arch>.tar.gz 压缩包安装
  --sha256 <哈希>      配合 --archive 指定期望的 SHA-256 校验值
  --readonly-bin       将二进制以 root:root 0755 装到 /usr/local/bin/minedeck（禁网页自更新，防同用户改写主程序）
  --uninstall          卸载 systemd 服务与程序二进制（保留 /var/lib/minedeck 内所有服务器存档、备份与配置数据）
  -h, --help           显示此帮助说明
EOF
}

die() {
  echo "错误: $*" >&2
  exit 1
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --version)
      [ "$#" -ge 2 ] || die "--version 需要提供版本号（例如 v3.3.1）"
      TARGET_VERSION="$2"
      shift 2
      ;;
    --archive)
      [ "$#" -ge 2 ] || die "--archive 需要提供压缩包路径"
      LOCAL_ARCHIVE="$2"
      shift 2
      ;;
    --sha256)
      [ "$#" -ge 2 ] || die "--sha256 需要提供 64 位十六进制哈希"
      EXPECTED_SHA256="$2"
      shift 2
      ;;
    --readonly-bin)
      READONLY_BIN=1
      shift
      ;;
    --uninstall)
      MODE="uninstall"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "未知参数: $1（使用 --help 查看用法）"
      ;;
  esac
done

[ "$(id -u)" -eq 0 ] || die "请使用 root 或 sudo 运行此脚本"
command -v systemctl >/dev/null 2>&1 || die "未检测到 systemd（systemctl），当前系统暂不支持此服务安装脚本"

stop_service_if_running() {
  local active_line active_state
  active_line="$(systemctl show -p ActiveState "$SERVICE_NAME" 2>/dev/null || true)"
  active_state="${active_line#ActiveState=}"
  case "$active_state" in
    ""|inactive|failed)
      return 0
      ;;
    *)
      echo "正在停止运行中的 ${SERVICE_NAME}..."
      systemctl stop "$SERVICE_NAME"
      ;;
  esac
}

check_data_paths_not_symlinks() {
  [ ! -L "$DATA_DIR" ] || die "安全检查失败: ${DATA_DIR} 不能是符号链接"
  if [ -e "$DATA_DIR" ] && [ ! -d "$DATA_DIR" ]; then
    die "安全检查失败: ${DATA_DIR} 已存在但不是目录"
  fi
  [ ! -L "$BIN_DIR" ] || die "安全检查失败: ${BIN_DIR} 不能是符号链接"
  if [ -e "$BIN_DIR" ] && [ ! -d "$BIN_DIR" ]; then
    die "安全检查失败: ${BIN_DIR} 已存在但不是目录"
  fi
  [ ! -L "$WRITABLE_BIN" ] || die "安全检查失败: ${WRITABLE_BIN} 不能是符号链接"
  if [ -e "$WRITABLE_BIN" ] && [ ! -f "$WRITABLE_BIN" ]; then
    die "安全检查失败: ${WRITABLE_BIN} 已存在但不是普通文件"
  fi
}

ensure_data_dir_safe() {
  [ ! -L "$DATA_DIR" ] || die "安全检查失败: ${DATA_DIR} 不能是符号链接"
  if [ -e "$DATA_DIR" ]; then
    [ -d "$DATA_DIR" ] || die "安全检查失败: ${DATA_DIR} 已存在但不是目录"
  else
    mkdir -p "$(dirname "$DATA_DIR")"
    mkdir -m 0750 "$DATA_DIR"
  fi
  [ ! -L "$DATA_DIR" ] && [ -d "$DATA_DIR" ] || die "安全检查失败: ${DATA_DIR} 状态异常"
  chown -h "${SERVICE_USER}:${SERVICE_GROUP}" "$DATA_DIR"
  chmod 0750 "$DATA_DIR"
}

run_as_service_user() {
  local script="$1"
  shift
  if command -v runuser >/dev/null 2>&1; then
    if getent group "$SERVICE_GROUP" >/dev/null 2>&1; then
      (cd / && runuser -u "$SERVICE_USER" -g "$SERVICE_GROUP" -- /bin/sh -eu -c "$script" minedeck-install "$@")
    else
      (cd / && runuser -u "$SERVICE_USER" -- /bin/sh -eu -c "$script" minedeck-install "$@")
    fi
  elif command -v su >/dev/null 2>&1; then
    local qscript qargs arg escaped
    qscript="$(printf '%s' "$script" | sed "s/'/'\\\\''/g")"
    qargs=""
    for arg in "$@"; do
      escaped="$(printf '%s' "$arg" | sed "s/'/'\\\\''/g")"
      qargs="${qargs} '${escaped}'"
    done
    (cd / && su -s /bin/sh "$SERVICE_USER" -c "exec /bin/sh -eu -c '${qscript}' minedeck-install${qargs}")
  else
    die "缺少 runuser 或 su 命令，无法降权至 ${SERVICE_USER} 执行目录操作"
  fi
}

install_writable_bin_as_service_user() {
  local src_bin="$1"
  check_data_paths_not_symlinks
  run_as_service_user '
    set -eu
    umask 027
    data_dir="$1"
    bin_dir="$2"
    target_bin="$3"

    if [ -L "$data_dir" ] || [ ! -d "$data_dir" ]; then
      echo "错误: 安全检查失败: ${data_dir} 不是合法目录" >&2
      exit 1
    fi
    if [ -L "$bin_dir" ]; then
      echo "错误: 安全检查失败: ${bin_dir} 不能是符号链接" >&2
      exit 1
    fi
    if [ -e "$bin_dir" ] && [ ! -d "$bin_dir" ]; then
      echo "错误: 安全检查失败: ${bin_dir} 已存在但不是目录" >&2
      exit 1
    fi
    if [ ! -e "$bin_dir" ]; then
      mkdir -m 0750 -- "$bin_dir"
    else
      chmod 0750 -- "$bin_dir"
    fi
    if [ -L "$bin_dir" ] || [ ! -d "$bin_dir" ]; then
      echo "错误: 安全检查失败: ${bin_dir} 状态异常" >&2
      exit 1
    fi
    if [ -L "$target_bin" ]; then
      echo "错误: 安全检查失败: ${target_bin} 不能是符号链接" >&2
      exit 1
    fi
    if [ -e "$target_bin" ] && [ ! -f "$target_bin" ]; then
      echo "错误: 安全检查失败: ${target_bin} 已存在但不是普通文件" >&2
      exit 1
    fi

    tmp_bin="$(mktemp "${target_bin}.tmp.XXXXXX")"
    cleanup_tmp() {
      if [ -n "${tmp_bin:-}" ]; then
        rm -f -- "$tmp_bin"
      fi
    }
    trap cleanup_tmp EXIT
    cat > "$tmp_bin"
    if [ ! -s "$tmp_bin" ]; then
      echo "错误: 写入临时程序文件失败（内容为空）" >&2
      exit 1
    fi
    chmod 0750 -- "$tmp_bin"
    if [ -L "$target_bin" ]; then
      echo "错误: 安全检查失败: ${target_bin} 不能是符号链接" >&2
      exit 1
    fi
    mv -f -- "$tmp_bin" "$target_bin"
    tmp_bin=""
    trap - EXIT
  ' "$DATA_DIR" "$BIN_DIR" "$WRITABLE_BIN" < "$src_bin"
}

remove_writable_bin_as_service_user() {
  check_data_paths_not_symlinks
  if [ ! -e "$BIN_DIR" ] && [ ! -L "$BIN_DIR" ]; then
    return 0
  fi
  if ! getent passwd "$SERVICE_USER" >/dev/null 2>&1; then
    die "系统用户 ${SERVICE_USER} 不存在，拒绝以 root 清理 ${BIN_DIR}，请手动检查后处理"
  fi
  run_as_service_user '
    set -eu
    data_dir="$1"
    bin_dir="$2"
    target_bin="$3"

    if [ -L "$data_dir" ] || [ ! -d "$data_dir" ]; then
      echo "错误: 安全检查失败: ${data_dir} 不是合法目录" >&2
      exit 1
    fi
    if [ -L "$bin_dir" ]; then
      echo "错误: 安全检查失败: ${bin_dir} 不能是符号链接" >&2
      exit 1
    fi
    if [ ! -e "$bin_dir" ]; then
      exit 0
    fi
    if [ ! -d "$bin_dir" ]; then
      echo "错误: 安全检查失败: ${bin_dir} 已存在但不是目录" >&2
      exit 1
    fi
    if [ -L "$target_bin" ]; then
      echo "错误: 安全检查失败: ${target_bin} 不能是符号链接" >&2
      exit 1
    fi
    if [ -e "$target_bin" ]; then
      if [ ! -f "$target_bin" ]; then
        echo "错误: 安全检查失败: ${target_bin} 已存在但不是普通文件" >&2
        exit 1
      fi
      rm -f -- "$target_bin"
    fi
    if [ ! -L "$bin_dir" ] && [ -d "$bin_dir" ]; then
      rmdir -- "$bin_dir" 2>/dev/null || true
    fi
  ' "$DATA_DIR" "$BIN_DIR" "$WRITABLE_BIN" < /dev/null
}

if [ "$MODE" = "uninstall" ]; then
  echo "正在停止并校验 MineDeck 系统服务与程序路径..."
  stop_service_if_running
  remove_writable_bin_as_service_user

  echo "正在移除 MineDeck 系统服务..."
  if systemctl list-unit-files "$SERVICE_NAME" >/dev/null 2>&1; then
    systemctl disable --now "$SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  rm -f "$UNIT_PATH"
  systemctl daemon-reload || true
  systemctl reset-failed "$SERVICE_NAME" >/dev/null 2>&1 || true

  # 只删除程序二进制与符号链接本身，绝不动 /var/lib/minedeck 下任何用户服务器存档、备份或配置。
  rm -f "$PUBLIC_BIN"

  echo "MineDeck 服务与程序文件已卸载。"
  echo "已完整保留数据目录 ${DATA_DIR}（服务器存档、备份与配置文件均未删除）。"
  exit 0
fi

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)
      echo "amd64"
      ;;
    aarch64|arm64)
      echo "arm64"
      ;;
    *)
      die "不支持的 CPU 架构: $(uname -m)（仅支持 amd64 与 arm64）"
      ;;
  esac
}

calc_sha256() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print tolower($1)}'
  else
    die "缺少 sha256sum 或 shasum 命令，无法核验安装包完整性"
  fi
}

fetch_to_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --connect-timeout 15 --max-time 600 -o "$dest" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -T 30 -O "$dest" "$url"
  else
    die "缺少 curl 或 wget 命令，无法联网下载安装包"
  fi
}

fetch_stdout() {
  local url="$1"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --connect-timeout 15 --max-time 30 "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -T 30 -O - "$url"
  else
    die "缺少 curl 或 wget 命令，无法查询版本信息"
  fi
}

resolve_nologin_shell() {
  for sh_path in /usr/sbin/nologin /sbin/nologin /bin/false; do
    if [ -x "$sh_path" ]; then
      echo "$sh_path"
      return 0
    fi
  done
  echo "/bin/false"
}

ensure_service_user() {
  local nologin
  nologin="$(resolve_nologin_shell)"
  if ! getent group "$SERVICE_GROUP" >/dev/null 2>&1; then
    if command -v groupadd >/dev/null 2>&1; then
      groupadd --system "$SERVICE_GROUP"
    else
      addgroup --system "$SERVICE_GROUP"
    fi
  fi
  if ! getent passwd "$SERVICE_USER" >/dev/null 2>&1; then
    if command -v useradd >/dev/null 2>&1; then
      useradd --system --gid "$SERVICE_GROUP" --home-dir "$DATA_DIR" --no-create-home --shell "$nologin" "$SERVICE_USER"
    else
      adduser --system --ingroup "$SERVICE_GROUP" --home "$DATA_DIR" --no-create-home --shell "$nologin" "$SERVICE_USER"
    fi
  fi
}

verify_extracted_dir() {
  local dir="$1"
  local bin_file="${dir}/minedeck"
  local svc_file="${dir}/minedeck.service"
  [ -f "$bin_file" ] && [ ! -L "$bin_file" ] || die "安装包内缺少普通文件 minedeck"
  [ -f "$svc_file" ] && [ ! -L "$svc_file" ] || die "安装包内缺少普通文件 minedeck.service"
  local magic
  magic="$(od -An -tx1 -N4 "$bin_file" | tr -d ' \n')"
  [ "$magic" = "7f454c46" ] || die "minedeck 不是有效的 Linux ELF 可执行文件"
}

STAGING_DIR=""
UNIT_TMP=""
BIN_TMP=""
cleanup() {
  if [ -n "${UNIT_TMP:-}" ]; then
    rm -f -- "$UNIT_TMP"
  fi
  if [ -n "${BIN_TMP:-}" ]; then
    rm -f -- "$BIN_TMP"
  fi
  if [ -n "${STAGING_DIR:-}" ] && [ -d "$STAGING_DIR" ]; then
    rm -rf -- "$STAGING_DIR"
  fi
}
trap cleanup EXIT

if [ -n "$LOCAL_ARCHIVE" ] && [ -n "$TARGET_VERSION" ]; then
  die "--archive 与 --version 不能同时使用"
fi

SCRIPT_DIR=""
if [ -n "${BASH_SOURCE[0]:-}" ]; then
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fi
SRC_DIR=""

if [ -n "$LOCAL_ARCHIVE" ]; then
  [ -f "$LOCAL_ARCHIVE" ] || die "找不到指定的压缩包: $LOCAL_ARCHIVE"
  if [ -n "$EXPECTED_SHA256" ]; then
    actual_sum="$(calc_sha256 "$LOCAL_ARCHIVE")"
    want_sum="$(printf '%s' "$EXPECTED_SHA256" | tr '[:upper:]' '[:lower:]')"
    [ "$actual_sum" = "$want_sum" ] || die "压缩包 SHA-256 校验失败（期望 ${want_sum}，实际 ${actual_sum}）"
  fi
  STAGING_DIR="$(mktemp -d)"
  tar --no-same-owner -xzf "$LOCAL_ARCHIVE" -C "$STAGING_DIR"
  verify_extracted_dir "$STAGING_DIR"
  SRC_DIR="$STAGING_DIR"
elif [ -z "$TARGET_VERSION" ] && [ -n "$SCRIPT_DIR" ] && [ -f "${SCRIPT_DIR}/minedeck" ] && [ -f "${SCRIPT_DIR}/minedeck.service" ]; then
  verify_extracted_dir "$SCRIPT_DIR"
  SRC_DIR="$SCRIPT_DIR"
else
  ARCH="$(detect_arch)"
  TAG="$TARGET_VERSION"
  if [ -z "$TAG" ]; then
    echo "正在查询官方最新版本..."
    rel_json="$(fetch_stdout "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null || true)"
    TAG="$(printf '%s' "$rel_json" | grep -o '"tag_name"[[:space:]]*:[[:space:]]*"[^"]*"' | head -n 1 | sed 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/' || true)"
    if [ -z "$TAG" ]; then
      site_json="$(fetch_stdout "https://minedeck.cn/data/latest.json" 2>/dev/null || true)"
      TAG="$(printf '%s' "$site_json" | tr '\r\n' '  ' | sed -n 's/.*"stable"[[:space:]]*:[[:space:]]*{//p' | grep -o '"tag"[[:space:]]*:[[:space:]]*"[^"]*"' | head -n 1 | sed 's/.*"tag"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/' || true)"
    fi
    [ -n "$TAG" ] || die "无法获取官方最新版本号，请使用 --version vX.Y.Z 显式指定"
  fi
  case "$TAG" in
    v*|V*) TAG="v${TAG#?}" ;;
    *) TAG="v${TAG}" ;;
  esac
  printf '%s' "$TAG" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' || die "版本号格式无效: $TAG"

  ASSET="minedeck-linux-${ARCH}.tar.gz"
  STAGING_DIR="$(mktemp -d)"
  SUMS_FILE="${STAGING_DIR}/SHA256SUMS"
  ARCHIVE_FILE="${STAGING_DIR}/${ASSET}"

  echo "正在从 GitHub 官方发布获取 ${TAG} 校验清单..."
  SUMS_URL="https://github.com/${REPO}/releases/download/${TAG}/SHA256SUMS"
  fetch_to_file "$SUMS_URL" "$SUMS_FILE" || die "获取官方 SHA256SUMS 失败（${SUMS_URL}）"

  WANT_SUM="$(tr -d '\r' < "$SUMS_FILE" | awk -v f="$ASSET" '{name=$NF; sub(/^\*/, "", name); if (name==f) {print tolower($1); exit}}')"
  printf '%s' "$WANT_SUM" | grep -Eq '^[0-9a-f]{64}$' || die "SHA256SUMS 中未找到 ${ASSET} 的有效校验值"

  echo "正在下载 ${ASSET} (${TAG})..."
  SITE_DL="https://dl.minedeck.cn/releases/${TAG}/${ASSET}"
  GH_DL="https://github.com/${REPO}/releases/download/${TAG}/${ASSET}"
  if ! fetch_to_file "$SITE_DL" "$ARCHIVE_FILE"; then
    rm -f "$ARCHIVE_FILE"
    fetch_to_file "$GH_DL" "$ARCHIVE_FILE" || die "下载 ${ASSET} 失败"
  fi

  ACTUAL_SUM="$(calc_sha256 "$ARCHIVE_FILE")"
  [ "$ACTUAL_SUM" = "$WANT_SUM" ] || die "${ASSET} SHA-256 校验失败（期望 ${WANT_SUM}，实际 ${ACTUAL_SUM}）"

  tar --no-same-owner -xzf "$ARCHIVE_FILE" -C "$STAGING_DIR"
  verify_extracted_dir "$STAGING_DIR"
  SRC_DIR="$STAGING_DIR"
fi

echo "正在准备系统用户与数据目录..."
stop_service_if_running
check_data_paths_not_symlinks
ensure_service_user
ensure_data_dir_safe

UNIT_TMP="$(mktemp "${UNIT_PATH}.tmp.XXXXXX")"
tr -d '\r' < "${SRC_DIR}/${SERVICE_NAME}" > "$UNIT_TMP"

if [ "$READONLY_BIN" -eq 1 ]; then
  echo "正在以只读程序模式安装到 ${PUBLIC_BIN}..."
  remove_writable_bin_as_service_user
  mkdir -p "$(dirname "$PUBLIC_BIN")"
  if [ -L "$PUBLIC_BIN" ]; then
    rm -f -- "$PUBLIC_BIN"
  elif [ -d "$PUBLIC_BIN" ]; then
    die "安全检查失败: ${PUBLIC_BIN} 已存在且为目录"
  fi
  BIN_TMP="$(mktemp "${PUBLIC_BIN}.tmp.XXXXXX")"
  install -o root -g root -m 0755 "${SRC_DIR}/minedeck" "$BIN_TMP"
  mv -f -- "$BIN_TMP" "$PUBLIC_BIN"
  BIN_TMP=""
  sed -i "s|^ExecStart=.*|ExecStart=${PUBLIC_BIN} -nogui -datadir ${DATA_DIR}|" "$UNIT_TMP"
else
  echo "正在安装程序到 ${WRITABLE_BIN} 并创建符号链接 ${PUBLIC_BIN}..."
  install_writable_bin_as_service_user "${SRC_DIR}/minedeck"
  mkdir -p "$(dirname "$PUBLIC_BIN")"
  if [ -d "$PUBLIC_BIN" ] && [ ! -L "$PUBLIC_BIN" ]; then
    die "安全检查失败: ${PUBLIC_BIN} 已存在且为目录"
  fi
  ln -sfn "$WRITABLE_BIN" "$PUBLIC_BIN"
fi

chmod 0644 "$UNIT_TMP"
chown root:root "$UNIT_TMP"
mv -f "$UNIT_TMP" "$UNIT_PATH"
UNIT_TMP=""

echo "正在启用并启动 ${SERVICE_NAME}..."
systemctl daemon-reload
systemctl enable "$SERVICE_NAME"
systemctl restart "$SERVICE_NAME"

cat <<EOF

MineDeck 已安装并启动。
- 数据目录: ${DATA_DIR}（权限 0750，属主 ${SERVICE_USER}:${SERVICE_GROUP}）
- 服务状态: sudo systemctl status minedeck
- 实时日志: sudo journalctl -u minedeck -f

首次使用与设置访问密码（以 minedeck 用户执行）:
  sudo -u ${SERVICE_USER} MINEDECK_DATA_DIR=${DATA_DIR} minedeck setup
  sudo -u ${SERVICE_USER} MINEDECK_DATA_DIR=${DATA_DIR} minedeck passwd
  sudo -u ${SERVICE_USER} MINEDECK_DATA_DIR=${DATA_DIR} minedeck url

若当前版本尚未合并命令行初始化子命令，可先通过日志查看本机启动令牌并用 SSH 端口转发访问:
  sudo journalctl -u minedeck -n 50 --no-pager
  ssh -L 27333:127.0.0.1:27333 <你的服务器>
EOF
