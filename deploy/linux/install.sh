#!/usr/bin/env bash
# MineDeck Linux 服务安装与卸载脚本
# 当前仅支持基于 systemd 的 Debian / Ubuntu（amd64、arm64）；RHEL 系（SELinux）暂未支持。
set -euo pipefail

REPO="Trasperioooooon/MineDeck"
SERVICE_NAME="minedeck.service"
UNIT_DIR="${MINEDECK_TEST_SYSTEMD_DIR:-/etc/systemd/system}"
UNIT_PATH="${UNIT_DIR%/}/${SERVICE_NAME}"
DROPIN_DIR="${UNIT_PATH}.d"
DNS_DROPIN_PATH="${DROPIN_DIR}/10-dns-allow.conf"
DATA_DIR="${MINEDECK_TEST_DATA_DIR:-/var/lib/minedeck}"
BIN_DIR="${DATA_DIR}/bin"
WRITABLE_BIN="${BIN_DIR}/minedeck"
PUBLIC_BIN="${MINEDECK_TEST_PUBLIC_BIN:-/usr/local/bin/minedeck}"
READONLY_DIR="${MINEDECK_TEST_READONLY_DIR:-/usr/local/lib/minedeck}"
READONLY_PROGRAM="${READONLY_DIR}/minedeck"
SERVICE_USER="minedeck"
SERVICE_GROUP="minedeck"

GITHUB_WEB_BASE="${MINEDECK_GITHUB_WEB:-https://github.com}"
GITHUB_API_BASE="${MINEDECK_GITHUB_API:-https://api.github.com}"
SITE_BASE="${MINEDECK_SITE_BASE:-https://minedeck.cn}"
DL_BASE="${MINEDECK_DL_BASE:-https://dl.minedeck.cn}"
OS_RELEASE_FILE="${MINEDECK_TEST_OS_RELEASE:-/etc/os-release}"
RESOLV_CONF_FILE="${MINEDECK_TEST_RESOLV_CONF:-/etc/resolv.conf}"

MODE="install"
READONLY_BIN=0
TARGET_VERSION=""
LOCAL_ARCHIVE=""
EXPECTED_SHA256=""
SERVICE_WAS_ACTIVE=0
INSTALL_COMPLETED=0
DNS_ALLOW_ENTRIES=""
DNS_DROPIN_WRITTEN=0
DNS_DROPIN_REMOVED=0

usage() {
  cat <<'EOF'
MineDeck Linux 服务安装脚本

支持系统:
  当前仅支持基于 systemd 的 Debian / Ubuntu（amd64、arm64）；RHEL 系（SELinux）暂未支持

用法:
  sudo bash install.sh [选项]

选项:
  --version <标签>     从官方发布下载指定版本安装（如 v3.3.1）并核验 SHA-256
  --archive <压缩包>   从本地 minedeck-linux-<arch>.tar.gz 压缩包安装
  --sha256 <哈希>      配合 --archive 指定期望的 SHA-256 校验值（64 位十六进制）
  --readonly-bin       将二进制以 root:root 0755 装到 /usr/local/lib/minedeck/minedeck（禁网页自更新，防同用户改写主程序）
  --uninstall          卸载 systemd 服务与程序二进制（保留系统用户与 /var/lib/minedeck 数据目录）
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

if [ -n "$EXPECTED_SHA256" ] && [ -z "$LOCAL_ARCHIVE" ]; then
  die "--sha256 只能配合 --archive 使用"
fi
if [ -n "$EXPECTED_SHA256" ] && ! printf '%s' "$EXPECTED_SHA256" | grep -Eq '^[0-9A-Fa-f]{64}$'; then
  die "--sha256 格式无效，必须为 64 位十六进制哈希"
fi
if [ -n "$LOCAL_ARCHIVE" ] && [ -n "$TARGET_VERSION" ]; then
  die "--archive 与 --version 不能同时使用"
fi

[ "$(id -u)" -eq 0 ] || die "请使用 root 或 sudo 运行此脚本"
command -v systemctl >/dev/null 2>&1 || die "未检测到 systemd（systemctl），当前系统暂不支持此服务安装脚本"
[ -d "${MINEDECK_TEST_SYSTEMD_RUNDIR:-/run/systemd/system}" ] || die "当前环境未以 systemd 作为初始化系统运行（如容器或未启用 systemd 的 WSL），无法安装系统服务"

stop_service_if_running() {
  local active_line active_state
  active_line="$(systemctl show -p ActiveState "$SERVICE_NAME" 2>/dev/null || true)"
  active_state="${active_line#ActiveState=}"
  case "$active_state" in
    ""|inactive|failed)
      return 0
      ;;
    *)
      if [ "$MODE" = "install" ]; then
        echo "检测到 ${SERVICE_NAME} 正在运行，升级前将先停止服务（运行中的 Minecraft 服务器会保存并关闭）..."
        SERVICE_WAS_ACTIVE=1
      else
        echo "正在停止运行中的 ${SERVICE_NAME}..."
      fi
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

  local foreign_entry
  foreign_entry="$(find "$DATA_DIR" -mindepth 1 \( ! -user "$SERVICE_USER" -o ! -group "$SERVICE_GROUP" \) -print -quit 2>/dev/null || true)"
  if [ -n "$foreign_entry" ]; then
    echo "警告: 检测到 ${DATA_DIR} 内存在非 ${SERVICE_USER}:${SERVICE_GROUP} 属主的条目（首个发现: ${foreign_entry}）。" >&2
    echo "      若此前曾用其他用户直接运行过 MineDeck，可能导致服务无权读写世界或配置，请人工核对非符号链接后修正属主。" >&2
  fi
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
    (cd / && su -s /bin/sh -c "$script" -- "$SERVICE_USER" minedeck-install "$@")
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
    chmod 0755 -- "$tmp_bin"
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
    for item in "$target_bin" "${target_bin}.prev"; do
      if [ -L "$item" ]; then
        echo "错误: 安全检查失败: ${item} 不能是符号链接" >&2
        exit 1
      fi
      if [ -e "$item" ]; then
        if [ ! -f "$item" ]; then
          echo "错误: 安全检查失败: ${item} 已存在但不是普通文件" >&2
          exit 1
        fi
        rm -f -- "$item"
      fi
    done
    if [ ! -L "$bin_dir" ] && [ -d "$bin_dir" ]; then
      rmdir -- "$bin_dir" 2>/dev/null || true
    fi
  ' "$DATA_DIR" "$BIN_DIR" "$WRITABLE_BIN" < /dev/null
}

check_readonly_paths_safe() {
  [ ! -L "$READONLY_DIR" ] || die "安全检查失败: ${READONLY_DIR} 不能是符号链接"
  if [ -e "$READONLY_DIR" ] && [ ! -d "$READONLY_DIR" ]; then
    die "安全检查失败: ${READONLY_DIR} 已存在但不是目录"
  fi
  [ ! -L "$READONLY_PROGRAM" ] || die "安全检查失败: ${READONLY_PROGRAM} 不能是符号链接"
  if [ -e "$READONLY_PROGRAM" ] && [ ! -f "$READONLY_PROGRAM" ]; then
    die "安全检查失败: ${READONLY_PROGRAM} 已存在但不是普通文件"
  fi
}

# 只读安装的程序单独放一个 root 所有的文件夹，命令行入口仍是包装脚本：程序没有指定数据目录时把自己所在的文件夹当数据目录，
# 直接放在 PATH 里会让 sudo minedeck passwd 这类命令改到别处的配置，还报告成功。
install_readonly_bin() {
  local src_bin="$1"
  check_readonly_paths_safe
  if [ ! -e "$READONLY_DIR" ]; then
    mkdir -p "$(dirname "$READONLY_DIR")"
    mkdir -m 0755 "$READONLY_DIR"
  fi
  chown root:root "$READONLY_DIR"
  chmod 0755 "$READONLY_DIR"
  BIN_TMP="$(mktemp "${READONLY_PROGRAM}.tmp.XXXXXX")"
  install -o root -g root -m 0755 "$src_bin" "$BIN_TMP"
  mv -f -- "$BIN_TMP" "$READONLY_PROGRAM"
  BIN_TMP=""
}

remove_readonly_bin() {
  check_readonly_paths_safe
  [ -e "$READONLY_DIR" ] || return 0
  rm -f -- "$READONLY_PROGRAM"
  rmdir -- "$READONLY_DIR" 2>/dev/null || true
}

# v3.5.0-beta.7 及以前的只读安装没有包装脚本，没有指定数据目录的子命令把配置写进了程序所在的文件夹（/usr/local/bin）。
# 服务从不读取这些文件；其中可能混有用户自己放的内容，因此只提示，不删除。
notice_misplaced_data() {
  local dir name
  dir="$(dirname "$PUBLIC_BIN")"
  if [ ! -f "${dir}/.minedeck.lock" ] || [ ! -f "${dir}/config.json" ]; then
    return 0
  fi
  echo ""
  echo "提示: ${dir} 中有旧版只读安装误写的 MineDeck 数据，服务没有使用这些文件:"
  for name in .minedeck.lock config.json secrets.json tunnels.json data servers backups cache imports runtimes logs; do
    if [ -e "${dir}/${name}" ]; then
      echo "  ${dir}/${name}"
    fi
  done
  if [ "$MODE" = "install" ]; then
    echo "  此前执行的 minedeck passwd、setup 等命令可能没有生效，请重新执行。"
  fi
  echo "  以上文件确认无用后可自行删除。"
}

# write_public_wrapper 写命令行入口 dest；target 是实际的程序，两种安装方式各在一处。
write_public_wrapper() {
  local dest="$1"
  local target="$2"
  mkdir -p "$(dirname "$dest")"
  if [ -L "$dest" ]; then
    rm -f -- "$dest"
  elif [ -d "$dest" ]; then
    die "安全检查失败: ${dest} 已存在且为目录"
  fi
  BIN_TMP="$(mktemp "${dest}.tmp.XXXXXX")"
  cat > "$BIN_TMP" <<WRAP_HEAD
#!/bin/sh
set -eu

DATA_DIR="${DATA_DIR}"
TARGET_BIN="${target}"
SERVICE_USER="${SERVICE_USER}"
SERVICE_GROUP="${SERVICE_GROUP}"
WRAP_HEAD
  cat >> "$BIN_TMP" <<'WRAP_EOF'
TARGET_DIR="${TARGET_BIN%/*}"

if [ -z "${MINEDECK_DATA_DIR:-}" ]; then
  MINEDECK_DATA_DIR="$DATA_DIR"
fi
export MINEDECK_DATA_DIR

uid="$(id -u)"
uname="$(id -un 2>/dev/null || true)"
if [ "$uid" -ne 0 ] && [ "$uname" != "$SERVICE_USER" ]; then
  echo "错误: 请改用 sudo minedeck ... 执行（会自动切换为 ${SERVICE_USER} 用户运行）" >&2
  exit 1
fi

if [ -L "$DATA_DIR" ] || [ ! -d "$DATA_DIR" ]; then
  echo "错误: 安全检查失败: ${DATA_DIR} 不是合法目录" >&2
  exit 1
fi
if [ -L "$TARGET_DIR" ] || [ ! -d "$TARGET_DIR" ]; then
  echo "错误: 安全检查失败: ${TARGET_DIR} 不是合法目录" >&2
  exit 1
fi
if [ -L "$TARGET_BIN" ] || [ ! -f "$TARGET_BIN" ] || [ ! -x "$TARGET_BIN" ]; then
  echo "错误: 安全检查失败: ${TARGET_BIN} 不存在、是符号链接或不可执行" >&2
  exit 1
fi

if [ "$uid" -eq 0 ]; then
  if command -v runuser >/dev/null 2>&1; then
    if getent group "$SERVICE_GROUP" >/dev/null 2>&1; then
      exec runuser -u "$SERVICE_USER" -g "$SERVICE_GROUP" -- /usr/bin/env "MINEDECK_DATA_DIR=${MINEDECK_DATA_DIR}" "$TARGET_BIN" "$@"
    else
      exec runuser -u "$SERVICE_USER" -- /usr/bin/env "MINEDECK_DATA_DIR=${MINEDECK_DATA_DIR}" "$TARGET_BIN" "$@"
    fi
  elif command -v su >/dev/null 2>&1; then
    exec su -s /bin/sh -c 'MINEDECK_DATA_DIR="$1"; target="$2"; shift 2; export MINEDECK_DATA_DIR; exec "$target" "$@"' -- "$SERVICE_USER" minedeck-wrap "${MINEDECK_DATA_DIR}" "$TARGET_BIN" "$@"
  else
    echo "错误: 缺少 runuser 或 su 命令，无法降权至 ${SERVICE_USER} 用户执行" >&2
    exit 1
  fi
fi

exec "$TARGET_BIN" "$@"
WRAP_EOF
  chown root:root "$BIN_TMP"
  chmod 0755 "$BIN_TMP"
  mv -f -- "$BIN_TMP" "$dest"
  BIN_TMP=""
}

# 检测 /etc/resolv.conf 中是否直接配置了落在 minedeck.service IPAddressDeny 网段内的 DNS 服务器
# （169.254.0.0/16、100.100.100.200/32、fd00:ec2::254/128）。
# 仅输出严格校验后的单主机 CIDR（IPv4 /32 或 IPv6 /128），按出现顺序去重，每行一条。
detect_blocked_dns_allow_entries() {
  if [ ! -r "$RESOLV_CONF_FILE" ]; then
    return 0
  fi
  tr -d '\r' < "$RESOLV_CONF_FILE" | LC_ALL=C awk '
    function is_ipv4_octet(v) {
      return (length(v) <= 3 && v ~ /^(0|[1-9][0-9]*)$/ && (v + 0) <= 255)
    }
    function is_ipv6_hextet(v) {
      return (length(v) >= 1 && length(v) <= 4 && v ~ /^[0-9a-f]+$/)
    }
    function pad4(v,    s) {
      s = sprintf("%4s", v)
      gsub(/ /, "0", s)
      return s
    }
    function normalize_ipv6(addr,    parts, n_parts, left_n, right_n, left, right, i, miss, full, idx) {
      if (addr == "" || index(addr, ":::") > 0) return ""
      n_parts = split(addr, parts, "::")
      if (n_parts > 2) return ""
      if (n_parts == 1) {
        left_n = split(parts[1], left, ":")
        if (left_n != 8) return ""
        for (i = 1; i <= 8; i++) {
          if (!is_ipv6_hextet(left[i])) return ""
          full[i] = pad4(left[i])
        }
      } else {
        left_n = (parts[1] == "") ? 0 : split(parts[1], left, ":")
        right_n = (parts[2] == "") ? 0 : split(parts[2], right, ":")
        if (left_n + right_n >= 8) return ""
        idx = 0
        for (i = 1; i <= left_n; i++) {
          if (!is_ipv6_hextet(left[i])) return ""
          idx++
          full[idx] = pad4(left[i])
        }
        miss = 8 - left_n - right_n
        for (i = 1; i <= miss; i++) {
          idx++
          full[idx] = "0000"
        }
        for (i = 1; i <= right_n; i++) {
          if (!is_ipv6_hextet(right[i])) return ""
          idx++
          full[idx] = pad4(right[i])
        }
      }
      return full[1] ":" full[2] ":" full[3] ":" full[4] ":" full[5] ":" full[6] ":" full[7] ":" full[8]
    }
    {
      line = $0
      sub(/[#;].*$/, "", line)
      sub(/^[ \t]+/, "", line)
      sub(/[ \t]+$/, "", line)
      if (line == "") next
      n = split(line, f, /[ \t]+/)
      if (n < 2 || f[1] != "nameserver") next
      raw = tolower(f[2])
      if (raw == "") next

      if (split(raw, o, ".") == 4 && is_ipv4_octet(o[1]) && is_ipv4_octet(o[2]) && is_ipv4_octet(o[3]) && is_ipv4_octet(o[4])) {
        if ((o[1] == "169" && o[2] == "254") || (o[1] == "100" && o[2] == "100" && o[3] == "100" && o[4] == "200")) {
          cidr = o[1] "." o[2] "." o[3] "." o[4] "/32"
          if (!seen[cidr]++) print cidr
        }
        next
      }

      if (index(raw, ":") > 0) {
        sub(/%.*$/, "", raw)
        norm6 = normalize_ipv6(raw)
        if (norm6 == "fd00:0ec2:0000:0000:0000:0000:0000:0254") {
          cidr = "fd00:ec2::254/128"
          if (!seen[cidr]++) print cidr
        }
      }
    }
  '
}

remove_dns_allow_dropin() {
  [ ! -L "$DROPIN_DIR" ] || die "安全检查失败: ${DROPIN_DIR} 不能是符号链接"
  if [ ! -e "$DROPIN_DIR" ]; then
    return 0
  fi
  [ -d "$DROPIN_DIR" ] || die "安全检查失败: ${DROPIN_DIR} 已存在但不是目录"
  [ ! -L "$DNS_DROPIN_PATH" ] || die "安全检查失败: ${DNS_DROPIN_PATH} 不能是符号链接"
  if [ -e "$DNS_DROPIN_PATH" ]; then
    [ -f "$DNS_DROPIN_PATH" ] || die "安全检查失败: ${DNS_DROPIN_PATH} 已存在但不是普通文件"
    rm -f -- "$DNS_DROPIN_PATH"
    DNS_DROPIN_REMOVED=1
  fi
  # 仅在目录为空时移除，保留用户通过 systemctl edit 创建的其他 drop-in（如 override.conf）。
  rmdir -- "$DROPIN_DIR" 2>/dev/null || true
}

sync_dns_allow_dropin() {
  local entries="$1"
  local cidr
  if [ -z "$entries" ]; then
    remove_dns_allow_dropin
    return 0
  fi

  [ ! -L "$DROPIN_DIR" ] || die "安全检查失败: ${DROPIN_DIR} 不能是符号链接"
  if [ -e "$DROPIN_DIR" ]; then
    [ -d "$DROPIN_DIR" ] || die "安全检查失败: ${DROPIN_DIR} 已存在但不是目录"
  else
    mkdir -m 0755 "$DROPIN_DIR"
    chmod 0755 "$DROPIN_DIR"
    chown root:root "$DROPIN_DIR"
  fi
  [ ! -L "$DROPIN_DIR" ] && [ -d "$DROPIN_DIR" ] || die "安全检查失败: ${DROPIN_DIR} 状态异常"

  [ ! -L "$DNS_DROPIN_PATH" ] || die "安全检查失败: ${DNS_DROPIN_PATH} 不能是符号链接"
  if [ -e "$DNS_DROPIN_PATH" ] && [ ! -f "$DNS_DROPIN_PATH" ]; then
    die "安全检查失败: ${DNS_DROPIN_PATH} 已存在但不是普通文件"
  fi

  DROPIN_TMP="$(mktemp "${DNS_DROPIN_PATH}.tmp.XXXXXX")"
  {
    echo "# 由 MineDeck install.sh 根据主机 /etc/resolv.conf 自动生成，重装或卸载时会自动更新/清理。"
    echo "# 因主机 DNS 落在 minedeck.service 的 IPAddressDeny 封禁网段内，仅放行对应单个地址以保证域名解析正常。"
    echo "# 注意：若该地址同时承担云主机实例元数据服务（如 169.254.169.254），该机器上对应元数据接口也会一并放开。"
    echo "[Service]"
    while IFS= read -r cidr; do
      [ -n "$cidr" ] || continue
      printf 'IPAddressAllow=%s\n' "$cidr"
    done <<< "$entries"
  } > "$DROPIN_TMP"
  chmod 0644 "$DROPIN_TMP"
  chown root:root "$DROPIN_TMP"
  [ ! -L "$DNS_DROPIN_PATH" ] || die "安全检查失败: ${DNS_DROPIN_PATH} 不能是符号链接"
  mv -f -- "$DROPIN_TMP" "$DNS_DROPIN_PATH"
  DROPIN_TMP=""
  DNS_DROPIN_WRITTEN=1
}

format_dns_allow_list() {
  local entries="$1"
  local entry out=""
  while IFS= read -r entry; do
    [ -n "$entry" ] || continue
    if [ -n "$out" ]; then
      out="${out}, ${entry}"
    else
      out="$entry"
    fi
  done <<< "$entries"
  printf '%s' "$out"
}

if [ "$MODE" = "uninstall" ]; then
  echo "正在停止并校验 MineDeck 系统服务与程序路径..."
  stop_service_if_running
  remove_writable_bin_as_service_user
  remove_readonly_bin

  echo "正在移除 MineDeck 系统服务..."
  if systemctl list-unit-files "$SERVICE_NAME" >/dev/null 2>&1; then
    systemctl disable --now "$SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  rm -f "$UNIT_PATH"
  remove_dns_allow_dropin
  systemctl daemon-reload || true
  systemctl reset-failed "$SERVICE_NAME" >/dev/null 2>&1 || true

  # 只删除程序二进制与包装脚本/软链本身，绝不动 /var/lib/minedeck 下任何用户服务器存档、备份或配置。
  rm -f "$PUBLIC_BIN"

  echo "MineDeck 服务与程序文件已卸载。"
  echo "已保留系统用户与组 ${SERVICE_USER}:${SERVICE_GROUP} 以及数据目录 ${DATA_DIR}（服务器存档、备份与配置文件均未删除）。"
  notice_misplaced_data
  exit 0
fi

check_supported_distro() {
  if [ ! -r "$OS_RELEASE_FILE" ]; then
    return 0
  fi
  local os_id os_id_like
  os_id="$(awk -F= '/^[[:space:]]*ID=/{v=$2; gsub(/["'\''[:space:]]/, "", v); print tolower(v); exit}' "$OS_RELEASE_FILE" 2>/dev/null || true)"
  os_id_like="$(awk -F= '/^[[:space:]]*ID_LIKE=/{v=$2; gsub(/["'\'']/, "", v); print tolower(v); exit}' "$OS_RELEASE_FILE" 2>/dev/null || true)"
  case "${os_id} ${os_id_like}" in
    *debian*|*ubuntu*)
      return 0
      ;;
    *)
      echo "提示: 当前发行版未在支持列表内（当前仅支持 Debian / Ubuntu；RHEL 等系统开启 SELinux 时，/var/lib/minedeck/bin 可能被拦截）。"
      ;;
  esac
}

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
    wget -q -t 1 -T 30 -O - "$url"
  else
    die "缺少 curl 或 wget 命令，无法查询版本信息"
  fi
}

# fetch_with_http_status 下载 url 到 dest，并向 stdout 输出 HTTP 状态码（网络不可达/超时/断流输出 000）。
fetch_with_http_status() {
  local url="$1"
  local dest="$2"
  local code rc hdr_tmp
  if command -v curl >/dev/null 2>&1; then
    rc=0
    code="$(curl -sSL --connect-timeout 15 --max-time 30 -w '%{http_code}' -o "$dest" "$url" 2>/dev/null)" || rc=$?
    if [ "$rc" -ne 0 ]; then
      case "$code" in
        404|410|5[0-9][0-9])
          echo "$code"
          ;;
        *)
          echo "000"
          ;;
      esac
      return 0
    fi
    echo "${code:-000}"
  elif command -v wget >/dev/null 2>&1; then
    hdr_tmp="$(mktemp)"
    rc=0
    wget -S -q -t 1 -T 30 -O "$dest" "$url" 2>"$hdr_tmp" || rc=$?
    code="$(awk '/^[[:space:]]*HTTP\/[0-9.]+[[:space:]]+[0-9]{3}/ { c=$2 } END { print c }' "$hdr_tmp" 2>/dev/null || true)"
    rm -f -- "$hdr_tmp"
    if [ "$rc" -ne 0 ] && [ "$rc" -ne 8 ]; then
      echo "000"
      return 0
    fi
    echo "${code:-000}"
  else
    die "缺少 curl 或 wget 命令，无法查询校验信息"
  fi
}

query_site_latest() {
  local mode="$1"
  local want_tag="${2:-}"
  local want_arch="${3:-}"
  LC_ALL=C awk -v mode="$mode" -v want_tag="$want_tag" -v want_arch="$want_arch" '
    function norm_tag(t) {
      if (substr(t, 1, 1) == "V") return "v" substr(t, 2)
      return t
    }
    BEGIN { s = "" }
    { s = s $0 "\n" }
    END {
      n = length(s)
      pos = 1
      depth = 0
      while (pos <= n) {
        c = substr(s, pos, 1)
        if (c == " " || c == "\t" || c == "\r" || c == "\n") {
          pos++; continue
        }
        if (c == "{") {
          if (depth > 0 && stack[depth] == "{" && state[depth] == 2) state[depth] = 3
          else if (depth > 0 && stack[depth] == "[" && state[depth] == 0) state[depth] = 1
          depth++
          stack[depth] = "{"
          state[depth] = 0
          key[depth] = ""
          pos++; continue
        }
        if (c == "}") {
          if (depth > 0) depth--
          pos++; continue
        }
        if (c == "[") {
          if (depth > 0 && stack[depth] == "{" && state[depth] == 2) state[depth] = 3
          else if (depth > 0 && stack[depth] == "[" && state[depth] == 0) state[depth] = 1
          depth++
          stack[depth] = "["
          state[depth] = 0
          key[depth] = ""
          pos++; continue
        }
        if (c == "]") {
          if (depth > 0) depth--
          pos++; continue
        }
        if (c == ":") {
          if (depth > 0 && stack[depth] == "{" && state[depth] == 1) state[depth] = 2
          pos++; continue
        }
        if (c == ",") {
          if (depth > 0 && (stack[depth] == "{" || stack[depth] == "[")) state[depth] = 0
          pos++; continue
        }
        if (c == "\"") {
          pos++
          val = ""
          closed = 0
          while (pos <= n) {
            ch = substr(s, pos, 1)
            if (ch == "\\") {
              pos++
              if (pos <= n) {
                val = val substr(s, pos, 1)
              }
              pos++
              continue
            }
            if (ch == "\"") {
              closed = 1
              pos++
              break
            }
            val = val ch
            pos++
          }
          if (!closed) exit 1
          if (depth > 0 && stack[depth] == "{") {
            if (state[depth] == 0) {
              key[depth] = val
              state[depth] = 1
            } else if (state[depth] == 2) {
              if (depth == 2 && (key[1] == "stable" || key[1] == "beta") && key[2] == "tag") {
                tags[key[1]] = val
              } else if (depth == 4 && (key[1] == "stable" || key[1] == "beta") && key[2] == "linux" && tolower(key[3]) == want_arch && key[4] == "sha256") {
                shas[key[1]] = val
              }
              state[depth] = 3
            }
          } else if (depth > 0 && stack[depth] == "[" && state[depth] == 0) {
            state[depth] = 1
          }
          continue
        }
        while (pos <= n) {
          ch = substr(s, pos, 1)
          if (ch == "," || ch == "}" || ch == "]" || ch == " " || ch == "\t" || ch == "\r" || ch == "\n") break
          pos++
        }
        if (depth > 0 && stack[depth] == "{" && state[depth] == 2) state[depth] = 3
        else if (depth > 0 && stack[depth] == "[" && state[depth] == 0) state[depth] = 1
      }

      if (mode == "stable_tag") {
        if (tags["stable"] != "") print tags["stable"]
        exit 0
      }
      if (mode == "linux_sha256") {
        wt = norm_tag(want_tag)
        if (norm_tag(tags["stable"]) == wt && shas["stable"] ~ /^[0-9A-Fa-f]{64}$/) {
          print tolower(shas["stable"])
          exit 0
        }
        if (norm_tag(tags["beta"]) == wt && shas["beta"] ~ /^[0-9A-Fa-f]{64}$/) {
          print tolower(shas["beta"])
          exit 0
        }
        exit 1
      }
    }
  '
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
  local nologin passwd_entry existing_uid existing_shell
  nologin="$(resolve_nologin_shell)"
  if ! getent group "$SERVICE_GROUP" >/dev/null 2>&1; then
    if command -v groupadd >/dev/null 2>&1; then
      groupadd --system "$SERVICE_GROUP"
    else
      addgroup --system "$SERVICE_GROUP"
    fi
  fi
  if passwd_entry="$(getent passwd "$SERVICE_USER" 2>/dev/null)"; then
    existing_uid="$(printf '%s' "$passwd_entry" | awk -F: '{print $3}')"
    existing_shell="$(printf '%s' "$passwd_entry" | awk -F: '{print $7}')"
    case "$existing_shell" in
      nologin|false|*/nologin|*/false)
        ;;
      *)
        if [ -n "$existing_uid" ] && [ "$existing_uid" -ge 1000 ] 2>/dev/null; then
          die "系统中已存在名为 ${SERVICE_USER} 的普通登录账户（UID=${existing_uid}，Shell=${existing_shell}），拒绝直接复用该账户运行服务"
        fi
        ;;
    esac
  else
    if command -v useradd >/dev/null 2>&1; then
      useradd --system --gid "$SERVICE_GROUP" --home-dir "$DATA_DIR" --no-create-home --shell "$nologin" "$SERVICE_USER"
    else
      adduser --system --ingroup "$SERVICE_GROUP" --home "$DATA_DIR" --no-create-home --shell "$nologin" "$SERVICE_USER"
    fi
  fi
}

verify_tar_archive_members() {
  local archive="$1"
  [ -s "$archive" ] || die "压缩包文件不存在或为空: ${archive}"
  gzip -t "$archive" >/dev/null 2>&1 || die "压缩包不是有效的 gzip 文件: ${archive}"

  local list_dir list_t list_tv err_msg
  list_dir="$(mktemp -d)"
  list_t="${list_dir}/list_t"
  list_tv="${list_dir}/list_tv"

  if ! LC_ALL=C tar -ztf "$archive" >"$list_t" 2>/dev/null; then
    rm -rf -- "$list_dir"
    die "读取压缩包条目列表失败（无效的 tar 归档）"
  fi
  if ! LC_ALL=C tar -ztvf "$archive" >"$list_tv" 2>/dev/null; then
    rm -rf -- "$list_dir"
    die "读取压缩包条目详情失败（无效的 tar 归档）"
  fi
  if [ ! -s "$list_t" ]; then
    rm -rf -- "$list_dir"
    die "压缩包内容为空"
  fi
  if [ "$(LC_ALL=C tr -cd '\000' < "$list_t" | wc -c)" -ne 0 ] || [ "$(LC_ALL=C tr -cd '\000' < "$list_tv" | wc -c)" -ne 0 ]; then
    rm -rf -- "$list_dir"
    die "压缩包条目包含非法空字符，已拒绝"
  fi

  if ! err_msg="$(LC_ALL=C awk -v tv_file="$list_tv" '
    BEGIN {
      n_tv = 0
      while ((getline line < tv_file) > 0) {
        n_tv++
        tv[n_tv] = line
      }
      close(tv_file)
      n_t = 0
    }
    {
      n_t++
      name = $0
      if (n_t > n_tv) {
        print "压缩包条目数量与详细列表不一致，已拒绝"
        bad = 1; exit 1
      }
      tvline = tv[n_t]
      if (name == "") {
        print "压缩包包含空路径条目，已拒绝"
        bad = 1; exit 1
      }
      if (index(name, "\\") > 0) {
        print "压缩包条目包含反斜杠（" name "），已拒绝"
        bad = 1; exit 1
      }
      if (name ~ /[\001-\037\177]/) {
        print "压缩包条目包含控制字符，已拒绝"
        bad = 1; exit 1
      }
      if (substr(name, 1, 1) == "/") {
        print "压缩包包含绝对路径条目（" name "），已拒绝"
        bad = 1; exit 1
      }
      nseg = split(name, segs, "/")
      for (i = 1; i <= nseg; i++) {
        if (segs[i] == "..") {
          print "压缩包包含路径穿越条目（" name "），已拒绝"
          bad = 1; exit 1
        }
      }
      if (split(tvline, f, /[ \t]+/) < 4) {
        print "压缩包条目详情格式异常（" name "），已拒绝"
        bad = 1; exit 1
      }
      mode = f[1]
      tchar = substr(mode, 1, 1)
      perms = substr(mode, 2, 9)
      tail = substr(mode, 11)
      if (length(mode) < 10 || perms !~ /^[rwxstST-]+$/ || (tail != "" && tail != "+" && tail != ".")) {
        print "压缩包条目权限字段异常（" mode " " name "），已拒绝"
        bad = 1; exit 1
      }
      if (tchar != "-" && tchar != "d") {
        print "压缩包包含不允许的非普通文件/目录条目（类型 " tchar "：" name "），已拒绝"
        bad = 1; exit 1
      }
      if (length(tvline) <= length(name) || substr(tvline, length(tvline) - length(name)) != " " name) {
        print "压缩包条目名称与详情不匹配（" name "），已拒绝"
        bad = 1; exit 1
      }
      if (tchar == "d") {
        if (name != "." && name != "./") {
          print "压缩包包含不允许的子目录条目（" name "），已拒绝"
          bad = 1; exit 1
        }
      } else {
        clean = name
        if (substr(clean, 1, 2) == "./") {
          clean = substr(clean, 3)
        }
        if (clean != "minedeck" && clean != "minedeck.service" && clean != "install.sh") {
          print "压缩包包含白名单外的条目（" name "），已拒绝"
          bad = 1; exit 1
        }
        if (seen[clean]++) {
          print "压缩包包含重复条目（" clean "），已拒绝"
          bad = 1; exit 1
        }
      }
    }
    END {
      if (bad) exit 1
      if (n_t != n_tv) {
        print "压缩包条目数量不一致，已拒绝"
        exit 1
      }
      if (!seen["minedeck"]) {
        print "压缩包缺少必需的普通文件 minedeck"
        exit 1
      }
      if (!seen["minedeck.service"]) {
        print "压缩包缺少必需的普通文件 minedeck.service"
        exit 1
      }
    }
  ' "$list_t")"; then
    rm -rf -- "$list_dir"
    die "${err_msg:-压缩包安全检查未通过}"
  fi
  rm -rf -- "$list_dir"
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
DROPIN_TMP=""
BIN_TMP=""
cleanup() {
  local rc=$?
  if [ -n "${UNIT_TMP:-}" ]; then
    rm -f -- "$UNIT_TMP"
  fi
  if [ -n "${DROPIN_TMP:-}" ]; then
    rm -f -- "$DROPIN_TMP"
  fi
  if [ -n "${BIN_TMP:-}" ]; then
    rm -f -- "$BIN_TMP"
  fi
  if [ -n "${STAGING_DIR:-}" ] && [ -d "$STAGING_DIR" ]; then
    rm -rf -- "$STAGING_DIR"
  fi
  if [ "$rc" -ne 0 ] && [ "${MODE:-}" = "install" ] && [ "${SERVICE_WAS_ACTIVE:-0}" -eq 1 ] && [ "${INSTALL_COMPLETED:-0}" -eq 0 ]; then
    echo "提示: 安装/升级过程中断，原运行中的 ${SERVICE_NAME} 已停止；排查问题后可执行: sudo systemctl start minedeck" >&2
  fi
}
trap cleanup EXIT

check_supported_distro

SCRIPT_DIR=""
if [ -n "${BASH_SOURCE[0]:-}" ]; then
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fi
SRC_DIR=""

if [ -n "$LOCAL_ARCHIVE" ]; then
  [ -f "$LOCAL_ARCHIVE" ] || die "找不到指定的压缩包: $LOCAL_ARCHIVE"
  if [ -z "$EXPECTED_SHA256" ]; then
    echo "警告: 未提供 --sha256，无法核验本地压缩包完整性与来源，而安装过程将以 root 权限更新系统服务！" >&2
    if [ ! -t 0 ]; then
      die "非交互环境必须附带 --sha256 <64位哈希> 后重试"
    fi
    printf '请输入 yes 确认继续安装（其他任意输入取消）: ' >&2
    confirm=""
    if ! IFS= read -r confirm; then
      confirm=""
    fi
    [ "$confirm" = "yes" ] || die "已取消安装"
  fi
  STAGING_DIR="$(mktemp -d)"
  chmod 0700 "$STAGING_DIR"
  EXTRACTED_DIR="${STAGING_DIR}/extracted"
  mkdir "$EXTRACTED_DIR"
  chmod 0700 "$EXTRACTED_DIR"
  ARCHIVE_COPY="${STAGING_DIR}/archive.tar.gz"
  # 一次性复制到私有临时目录后再核验哈希、成员与解包，消除外部路径 TOCTOU 替换风险。
  cp -L -- "$LOCAL_ARCHIVE" "$ARCHIVE_COPY" || die "复制压缩包失败: $LOCAL_ARCHIVE"
  [ ! -L "$ARCHIVE_COPY" ] && [ -f "$ARCHIVE_COPY" ] && [ -s "$ARCHIVE_COPY" ] || die "压缩包副本无效或为空: $ARCHIVE_COPY"
  chmod 0600 "$ARCHIVE_COPY"
  if [ -n "$EXPECTED_SHA256" ]; then
    actual_sum="$(calc_sha256 "$ARCHIVE_COPY")"
    want_sum="$(printf '%s' "$EXPECTED_SHA256" | tr '[:upper:]' '[:lower:]')"
    [ "$actual_sum" = "$want_sum" ] || die "压缩包 SHA-256 校验失败（期望 ${want_sum}，实际 ${actual_sum}）"
  fi
  verify_tar_archive_members "$ARCHIVE_COPY"
  tar --no-same-owner --no-same-permissions -xzf "$ARCHIVE_COPY" -C "$EXTRACTED_DIR"
  verify_extracted_dir "$EXTRACTED_DIR"
  SRC_DIR="$EXTRACTED_DIR"
elif [ -z "$TARGET_VERSION" ] && [ -n "$SCRIPT_DIR" ] && [ -f "${SCRIPT_DIR}/minedeck" ] && [ -f "${SCRIPT_DIR}/minedeck.service" ]; then
  verify_extracted_dir "$SCRIPT_DIR"
  SRC_DIR="$SCRIPT_DIR"
else
  ARCH="$(detect_arch)"
  TAG="$TARGET_VERSION"
  if [ -z "$TAG" ]; then
    echo "正在查询官方最新版本..."
    rel_json="$(fetch_stdout "${GITHUB_API_BASE%/}/repos/${REPO}/releases/latest" 2>/dev/null || true)"
    TAG="$(printf '%s' "$rel_json" | grep -o '"tag_name"[[:space:]]*:[[:space:]]*"[^"]*"' | head -n 1 | sed 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/' || true)"
    if [ -z "$TAG" ]; then
      site_json="$(fetch_stdout "${SITE_BASE%/}/data/latest.json" 2>/dev/null || true)"
      if [ -n "$site_json" ]; then
        TAG="$(printf '%s' "$site_json" | query_site_latest stable_tag || true)"
      fi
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
  SUMS_URL="${GITHUB_WEB_BASE%/}/${REPO}/releases/download/${TAG}/SHA256SUMS"
  SUMS_CODE="$(fetch_with_http_status "$SUMS_URL" "$SUMS_FILE")"
  WANT_SUM=""
  case "$SUMS_CODE" in
    200)
      WANT_SUM="$(tr -d '\r' < "$SUMS_FILE" | awk -v f="$ASSET" '{name=$NF; sub(/^\*/, "", name); if (name==f) {print tolower($1); exit}}')"
      printf '%s' "$WANT_SUM" | grep -Eq '^[0-9a-f]{64}$' || die "GitHub SHA256SUMS (HTTP 200) 中未找到 ${ASSET} 的有效校验值（该官方发布未附带此 Linux 安装包），已拒绝降级"
      ;;
    404|410)
      die "获取 GitHub 官方 SHA256SUMS 失败（HTTP ${SUMS_CODE}：${SUMS_URL}），拒绝降级安装"
      ;;
    000|5[0-9][0-9])
      SITE_JSON="$(fetch_stdout "${SITE_BASE%/}/data/latest.json" 2>/dev/null || true)"
      if [ -n "$SITE_JSON" ]; then
        WANT_SUM="$(printf '%s' "$SITE_JSON" | query_site_latest linux_sha256 "$TAG" "$ARCH" || true)"
      fi
      if printf '%s' "$WANT_SUM" | grep -Eq '^[0-9a-f]{64}$'; then
        echo "提示: 无法连接 GitHub 获取官方 SHA256SUMS，本次使用官网版本清单（minedeck.cn/data/latest.json）中的 ${ASSET} SHA-256 校验值。"
      else
        die "无法从 GitHub 获取官方 SHA256SUMS（状态 ${SUMS_CODE}），且官网版本清单中未找到 ${TAG} 对应的 ${ASSET} 校验值；可手动下载压缩包后使用 --archive <压缩包> --sha256 <哈希> 安装"
      fi
      ;;
    *)
      die "获取 GitHub 官方 SHA256SUMS 失败（HTTP ${SUMS_CODE}：${SUMS_URL}）"
      ;;
  esac

  echo "正在下载 ${ASSET} (${TAG})..."
  SITE_DL="${DL_BASE%/}/releases/${TAG}/${ASSET}"
  GH_DL="${GITHUB_WEB_BASE%/}/${REPO}/releases/download/${TAG}/${ASSET}"
  if ! fetch_to_file "$SITE_DL" "$ARCHIVE_FILE"; then
    rm -f "$ARCHIVE_FILE"
    fetch_to_file "$GH_DL" "$ARCHIVE_FILE" || die "下载 ${ASSET} 失败"
  fi

  ACTUAL_SUM="$(calc_sha256 "$ARCHIVE_FILE")"
  [ "$ACTUAL_SUM" = "$WANT_SUM" ] || die "${ASSET} SHA-256 校验失败（期望 ${WANT_SUM}，实际 ${ACTUAL_SUM}）"

  verify_tar_archive_members "$ARCHIVE_FILE"
  tar --no-same-owner --no-same-permissions -xzf "$ARCHIVE_FILE" -C "$STAGING_DIR"
  verify_extracted_dir "$STAGING_DIR"
  SRC_DIR="$STAGING_DIR"
fi

echo "正在准备系统用户与数据目录..."
stop_service_if_running
check_data_paths_not_symlinks
check_readonly_paths_safe
ensure_service_user
ensure_data_dir_safe

DNS_ALLOW_ENTRIES="$(detect_blocked_dns_allow_entries)"

mkdir -p "$UNIT_DIR"
UNIT_TMP="$(mktemp "${UNIT_PATH}.tmp.XXXXXX")"
tr -d '\r' < "${SRC_DIR}/${SERVICE_NAME}" > "$UNIT_TMP"

if [ "$READONLY_BIN" -eq 1 ]; then
  echo "正在以只读程序模式安装到 ${READONLY_PROGRAM} 并安装降权包装脚本 ${PUBLIC_BIN}..."
  install_readonly_bin "${SRC_DIR}/minedeck"
  write_public_wrapper "$PUBLIC_BIN" "$READONLY_PROGRAM"
  remove_writable_bin_as_service_user
  sed -i "s|^ExecStart=.*|ExecStart=${READONLY_PROGRAM} -nogui -datadir ${DATA_DIR}|" "$UNIT_TMP"
else
  echo "正在安装程序到 ${WRITABLE_BIN} 并安装降权包装脚本 ${PUBLIC_BIN}..."
  install_writable_bin_as_service_user "${SRC_DIR}/minedeck"
  write_public_wrapper "$PUBLIC_BIN" "$WRITABLE_BIN"
  remove_readonly_bin
fi

chmod 0644 "$UNIT_TMP"
chown root:root "$UNIT_TMP"
mv -f "$UNIT_TMP" "$UNIT_PATH"
UNIT_TMP=""

sync_dns_allow_dropin "$DNS_ALLOW_ENTRIES"

echo "正在启用并启动 ${SERVICE_NAME}..."
systemctl daemon-reload
systemctl enable "$SERVICE_NAME"
systemctl restart "$SERVICE_NAME"
INSTALL_COMPLETED=1

cat <<EOF

MineDeck 已安装并启动。
- 数据目录: ${DATA_DIR}（权限 0750，属主 ${SERVICE_USER}:${SERVICE_GROUP}）
- 服务状态: sudo systemctl status minedeck
- 实时日志: sudo journalctl -u minedeck -f
EOF
if [ "$DNS_DROPIN_WRITTEN" -eq 1 ]; then
  DNS_ALLOW_LIST="$(format_dns_allow_list "$DNS_ALLOW_ENTRIES")"
  echo "- DNS 放行: 检测到 ${RESOLV_CONF_FILE} 使用了封禁网段内的 DNS（${DNS_ALLOW_LIST}），已写入 ${DNS_DROPIN_PATH} 放行该地址（注意：同地址的云主机实例元数据接口也会一并放开）"
elif [ "$DNS_DROPIN_REMOVED" -eq 1 ]; then
  echo "- DNS 放行: 当前 ${RESOLV_CONF_FILE} 未使用封禁网段内的 DNS，已自动清理旧放行配置 ${DNS_DROPIN_PATH}"
fi
echo ""

cat <<EOF
首次使用与设置访问密码（${PUBLIC_BIN} 包装脚本会自动降权为 ${SERVICE_USER} 用户并绑定数据目录）:
  sudo minedeck setup
  （执行 setup 修改监听模式或证书后，需执行 sudo systemctl restart minedeck 重启服务生效）
  sudo minedeck passwd
  sudo minedeck url

沙箱与外部目录说明:
  服务默认开启严格沙箱（仅允许写入 ${DATA_DIR} 且隐藏 /home）。
  如需将服务器或备份放到其他挂载盘，或接管外部目录，请执行:
    sudo systemctl edit minedeck
  写入 [Service] 与 ReadWritePaths=/你的目录 后重启服务（sudo systemctl restart minedeck）。
EOF
notice_misplaced_data
