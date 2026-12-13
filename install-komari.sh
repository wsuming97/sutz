#!/usr/bin/env bash
set -euo pipefail

# Color definitions for terminal output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
NC='\033[0m' # No Color

# Logging functions
log_info() {
    echo -e "$1"
}

log_success() {
    echo -e "${GREEN}$1${NC}"
}

log_error() {
    echo -e "${RED}$1${NC}" >&2
}

log_step() {
    echo -e "${YELLOW}$1${NC}"
}

# Global variables
INSTALL_DIR="/opt/komari"
DATA_DIR="/opt/komari"
SERVICE_NAME="komari"
SERVICE_USER="komari"
BINARY_PATH="$INSTALL_DIR/komari"
DEFAULT_PORT="25774"
LISTEN_PORT=""
RELEASE_REPO="${KOMARI_RELEASE_REPO:-komari-monitor/komari}"
RELEASE_VERSION="${KOMARI_VERSION:-latest}"

# Show banner
show_banner() {
    clear || true
    echo "=============================================================="
    echo "            Komari Monitoring System Installer"
    echo "       https://github.com/${RELEASE_REPO}"
    echo "=============================================================="
    echo
}

# Check if running as root
check_root() {
    if [[ "${EUID}" -ne 0 ]]; then
        log_error "请使用 root 权限运行此脚本"
        exit 1
    fi
}

# Check for systemd
check_systemd() {
    command -v systemctl >/dev/null 2>&1
}

# Detect system architecture
detect_arch() {
    local arch
    arch="$(uname -m)"
    case "${arch}" in
        x86_64)
            echo "amd64"
            ;;
        aarch64|arm64)
            echo "arm64"
            ;;
        i386|i686)
            echo "386"
            ;;
        riscv64)
            echo "riscv64"
            ;;
        *)
            log_error "不支持的架构: ${arch}"
            exit 1
            ;;
    esac
}

# Check if Komari is already installed
is_installed() {
    [[ -f "$BINARY_PATH" ]]
}

# Install dependencies
install_dependencies() {
    log_step "检查并安装依赖..."

    if ! command -v curl >/dev/null 2>&1; then
        if command -v apt-get >/dev/null 2>&1; then
            log_info "使用 apt-get 安装依赖..."
            apt-get update -y
            apt-get install -y curl ca-certificates
        elif command -v dnf >/dev/null 2>&1; then
            log_info "使用 dnf 安装依赖..."
            dnf install -y curl ca-certificates
        elif command -v yum >/dev/null 2>&1; then
            log_info "使用 yum 安装依赖..."
            yum install -y curl ca-certificates
        elif command -v apk >/dev/null 2>&1; then
            log_info "使用 apk 安装依赖..."
            apk add --no-cache curl ca-certificates
        else
            log_error "未找到支持的包管理器 (apt-get/dnf/yum/apk)"
            exit 1
        fi
    fi
}

ensure_service_user() {
    if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
        if command -v useradd >/dev/null 2>&1; then
            useradd --system --no-create-home --shell /usr/sbin/nologin "${SERVICE_USER}" || true
        elif command -v adduser >/dev/null 2>&1; then
            adduser -S -D -H "${SERVICE_USER}" || true
        fi
    fi
}

download_binary_atomic() {
    local arch="$1"
    local dest="$2"
    local file_name="komari-linux-${arch}"
    local download_url
    if [[ "${RELEASE_VERSION}" == "latest" ]]; then
        download_url="https://github.com/${RELEASE_REPO}/releases/latest/download/${file_name}"
    else
        download_url="https://github.com/${RELEASE_REPO}/releases/download/${RELEASE_VERSION}/${file_name}"
    fi

    local tmp_dir tmp_bin
    tmp_dir="$(mktemp -d)"
    tmp_bin="${tmp_dir}/${file_name}"

    log_step "下载 Komari 二进制文件..."
    log_info "URL: ${download_url}"

    if ! curl -fsSL --retry 3 --retry-delay 2 -o "${tmp_bin}" "${download_url}"; then
        rm -rf "${tmp_dir}"
        log_error "下载失败: ${download_url}"
        return 1
    fi

    # Verify non-empty ELF header (prevents chmod +x on 404/HTML error page)
    if [[ ! -s "${tmp_bin}" ]] || ! head -c 4 "${tmp_bin}" | grep -q $'\x7fELF'; then
        rm -rf "${tmp_dir}"
        log_error "下载的文件不是有效的 Linux ELF 可执行文件"
        return 1
    fi

    if [[ -n "${KOMARI_SHA256:-}" ]]; then
        if command -v sha256sum >/dev/null 2>&1; then
            if ! echo "${KOMARI_SHA256}  ${tmp_bin}" | sha256sum -c -; then
                rm -rf "${tmp_dir}"
                log_error "SHA256 校验失败"
                return 1
            fi
        fi
    fi

    chmod 0755 "${tmp_bin}"
    mv -f "${tmp_bin}" "${dest}"
    rm -rf "${tmp_dir}"
}

# Binary installation
install_binary() {
    log_step "开始二进制安装..."

    if is_installed; then
        log_info "Komari 已安装。要升级，请使用升级选项。"
        return 0
    fi

    # 监听端口输入，校验范围 1-65535
    while true; do
        read -r -p "请输入监听端口 [默认: ${DEFAULT_PORT}]: " input_port
        if [[ -z "${input_port}" ]]; then
            LISTEN_PORT="${DEFAULT_PORT}"
            break
        elif [[ "${input_port}" =~ ^[0-9]+$ ]] && (( input_port >= 1 && input_port <= 65535 )); then
            LISTEN_PORT="${input_port}"
            break
        else
            log_error "端口号无效，请输入 1-65535 之间的数字。"
        fi
    done

    install_dependencies
    ensure_service_user

    local arch
    arch="$(detect_arch)"
    log_info "检测到架构: ${arch}"

    log_step "创建安装与数据目录: ${INSTALL_DIR}"
    mkdir -p "${INSTALL_DIR}" "${DATA_DIR}/data"

    download_binary_atomic "${arch}" "${BINARY_PATH}"

    if id -u "${SERVICE_USER}" >/dev/null 2>&1; then
        chown -R "${SERVICE_USER}:${SERVICE_USER}" "${INSTALL_DIR}" "${DATA_DIR}"
    fi
    log_success "Komari 二进制文件安装完成: ${BINARY_PATH}"

    if ! check_systemd; then
        log_step "警告：未检测到 systemd，跳过服务创建。"
        log_step "您可以从命令行手动运行 Komari："
        log_step "    ${BINARY_PATH} server -l 0.0.0.0:${LISTEN_PORT}"
        echo
        log_success "安装完成！"
        return 0
    fi

    create_systemd_service "${LISTEN_PORT}"

    systemctl daemon-reload
    systemctl enable "${SERVICE_NAME}.service"
    systemctl start "${SERVICE_NAME}.service"

    sleep 2
    if systemctl is-active --quiet "${SERVICE_NAME}.service"; then
        log_success "Komari 服务启动成功"
        show_access_info "${LISTEN_PORT}"
    else
        log_error "Komari 服务启动失败"
        log_info "查看日志: journalctl -u ${SERVICE_NAME} -n 50 --no-pager"
        return 1
    fi
}

# Create systemd service file
create_systemd_service() {
    local port="$1"
    log_step "创建 systemd 服务..."

    local run_user="root"
    if id -u "${SERVICE_USER}" >/dev/null 2>&1; then
        run_user="${SERVICE_USER}"
    fi

    local service_file="/etc/systemd/system/${SERVICE_NAME}.service"
    cat > "${service_file}" << EOF
[Unit]
Description=Komari Monitor Service
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${BINARY_PATH} server -l 0.0.0.0:${port}
WorkingDirectory=${DATA_DIR}
Restart=always
RestartSec=3s
User=${run_user}
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ReadWritePaths=${DATA_DIR}

[Install]
WantedBy=multi-user.target
EOF

    log_success "systemd 服务文件创建完成 (User=${run_user})"
}

# Show access information
show_access_info() {
    local port="${1:-$DEFAULT_PORT}"
    local host_ip
    host_ip="$(hostname -I 2>/dev/null | awk '{print $1}' || echo '127.0.0.1')"
    echo
    log_success "安装完成！"
    echo
    log_info "访问信息："
    log_info "  URL: http://${host_ip}:${port}"
    log_info "  初始化：首次访问面板时，请在 Web 初始化向导中设置管理员账号与密码。"
    echo
    log_info "服务管理命令："
    log_info "  状态:  systemctl status ${SERVICE_NAME}"
    log_info "  启动:  systemctl start ${SERVICE_NAME}"
    log_info "  停止:  systemctl stop ${SERVICE_NAME}"
    log_info "  重启:  systemctl restart ${SERVICE_NAME}"
    log_info "  日志:  journalctl -u ${SERVICE_NAME} -f"
}

# Upgrade function
upgrade_komari() {
    log_step "升级 Komari..."

    if ! is_installed; then
        log_error "Komari 未安装。请先安装它。"
        return 1
    fi

    if ! check_systemd; then
        log_error "未检测到 systemd。无法管理服务。"
        return 1
    fi

    local arch
    arch="$(detect_arch)"
    local backup_file
    backup_file="${BINARY_PATH}.backup.$(date +%Y%m%d_%H%M%S)"

    log_step "停止 Komari 服务..."
    systemctl stop "${SERVICE_NAME}.service"

    log_step "备份当前二进制文件至: ${backup_file}"
    cp -p "${BINARY_PATH}" "${backup_file}"

    log_step "下载最新版本..."
    if ! download_binary_atomic "${arch}" "${BINARY_PATH}"; then
        log_error "下载失败，正在从精确备份恢复: ${backup_file}"
        mv -f "${backup_file}" "${BINARY_PATH}"
        systemctl start "${SERVICE_NAME}.service" || true
        return 1
    fi

    if id -u "${SERVICE_USER}" >/dev/null 2>&1; then
        chown "${SERVICE_USER}:${SERVICE_USER}" "${BINARY_PATH}"
    fi

    log_step "重启 Komari 服务..."
    systemctl start "${SERVICE_NAME}.service"

    sleep 2
    if systemctl is-active --quiet "${SERVICE_NAME}.service"; then
        log_success "Komari 升级成功"
    else
        log_error "服务在升级后未能启动，正在自动回滚至 ${backup_file}..."
        mv -f "${backup_file}" "${BINARY_PATH}"
        systemctl start "${SERVICE_NAME}.service" || true
        return 1
    fi
}

# Uninstall function
uninstall_komari() {
    log_step "卸载 Komari..."

    if ! is_installed; then
        log_info "Komari 未安装"
        return 0
    fi

    read -r -p "这将删除 Komari。您确定吗？(Y/n): " confirm
    if [[ "${confirm}" =~ ^[Nn]$ ]]; then
        log_info "卸载已取消"
        return 0
    fi

    if check_systemd; then
        log_step "停止并禁用服务..."
        systemctl stop "${SERVICE_NAME}.service" >/dev/null 2>&1 || true
        systemctl disable "${SERVICE_NAME}.service" >/dev/null 2>&1 || true
        rm -f "/etc/systemd/system/${SERVICE_NAME}.service"
        systemctl daemon-reload
        log_success "systemd 服务已删除"
    fi

    log_step "删除二进制文件..."
    rm -f "${BINARY_PATH}"
    rmdir "${INSTALL_DIR}" 2>/dev/null || log_info "数据目录 ${INSTALL_DIR} 不为空，未删除"
    log_success "Komari 二进制文件已删除"

    log_success "Komari 卸载完成"
    log_info "数据文件保留在 ${DATA_DIR}"
}

# Show service status
show_status() {
    if ! is_installed; then
        log_error "Komari 未安装"
        return 1
    fi
    if ! check_systemd; then
        log_error "未检测到 systemd。无法获取服务状态。"
        return 1
    fi
    log_step "Komari 服务状态:"
    systemctl status "${SERVICE_NAME}.service" --no-pager -l
}

# Show service logs
show_logs() {
    if ! is_installed; then
        log_error "Komari 未安装"
        return 1
    fi
    if ! check_systemd; then
        log_error "未检测到 systemd。无法获取服务日志。"
        return 1
    fi
    log_step "查看 Komari 服务日志..."
    journalctl -u "${SERVICE_NAME}" -f --no-pager
}

# Restart service
restart_service() {
    if ! is_installed; then
        log_error "Komari 未安装"
        return 1
    fi
    if ! check_systemd; then
        log_error "未检测到 systemd。无法重启服务。"
        return 1
    fi
    log_step "重启 Komari 服务..."
    systemctl restart "${SERVICE_NAME}.service"
    if systemctl is-active --quiet "${SERVICE_NAME}.service"; then
        log_success "服务重启成功"
    else
        log_error "服务重启失败"
        return 1
    fi
}

# Stop service
stop_service() {
    if ! is_installed; then
        log_error "Komari 未安装"
        return 1
    fi
    if ! check_systemd; then
        log_error "未检测到 systemd。无法停止服务。"
        return 1
    fi
    log_step "停止 Komari 服务..."
    systemctl stop "${SERVICE_NAME}.service"
    log_success "服务已停止"
}

# Main menu
main_menu() {
    show_banner
    echo "请选择操作："
    echo "  1) 安装 Komari"
    echo "  2) 升级 Komari"
    echo "  3) 卸载 Komari"
    echo "  4) 查看状态"
    echo "  5) 查看日志"
    echo "  6) 重启服务"
    echo "  7) 停止服务"
    echo "  8) 退出"
    echo

    read -r -p "输入选项 [1-8]: " choice

    case "${choice}" in
        1) install_binary ;;
        2) upgrade_komari ;;
        3) uninstall_komari ;;
        4) show_status ;;
        5) show_logs ;;
        6) restart_service ;;
        7) stop_service ;;
        8) exit 0 ;;
        *) log_error "无效选项" ;;
    esac
}

# Main execution
check_root
main_menu
