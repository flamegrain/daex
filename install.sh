#!/usr/bin/env bash
# ==============================================================================
# daeX OS 交互式安装与运维部署脚本
# 项目主页: https://github.com/flamegrain/daex
# 支持底座: Debian / Armbian / Ubuntu (systemd) & OpenWrt / ImmortalWrt (procd)
# 支持架构: x86_64 (amd64), aarch64 (arm64), armv7
# ==============================================================================

set -e

# 常量定义
APP_NAME="daex"
APP_DESC="daeX - dae Transparent Proxy WebUI & OS Console"
INSTALL_BIN_DIR="/usr/local/bin"
TARGET_BIN="${INSTALL_BIN_DIR}/${APP_NAME}"
SYSTEMD_SERVICE_FILE="/etc/systemd/system/${APP_NAME}.service"
PROCD_INIT_FILE="/etc/init.d/${APP_NAME}"
DEFAULT_PORT="9091"
DEFAULT_HOST="0.0.0.0"
DEFAULT_DAE_BIN="/usr/local/bin/dae"
DEFAULT_DAE_SERVICE="dae"
DEFAULT_MOSDNS_BIN="/usr/local/bin/mosdns"
DEFAULT_MOSDNS_SERVICE="mosdns"
DEFAULT_MOSDNS_PORT="5335"
DEFAULT_MOSDNS_API="127.0.0.1:8338"
BACKUP_BASE_DIR="/var/log/daex/backups"
GITHUB_REPO="flamegrain/daex"
DAE_REPO="daeuniverse/dae"
MOSDNS_REPO="IrineSistiana/mosdns"

# 配色定义
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
BLUE='\033[0;34m'
CYAN='\033[0;36m'
DIM='\033[2m'
BOLD='\033[1m'
NC='\033[0m'

info()    { echo -e "${BLUE}[INFO]${NC} $*"; }
success() { echo -e "${GREEN}[OK]${NC} $*"; }
warn()    { echo -e "${YELLOW}[WARN]${NC} $*"; }
error()   { echo -e "${RED}[ERROR]${NC} $*" >&2; }
fatal()   { echo -e "${RED}[FATAL]${NC} $*" >&2; exit 1; }

# ------------------------------------------------------------------------------
# TTY 安全交互基础函数（完美兼容 curl -fsSL ... | sudo bash）
# ------------------------------------------------------------------------------
has_tty() {
    [[ -t 0 ]] || [[ -r /dev/tty && -w /dev/tty ]]
}

is_interactive() {
    [[ "${NON_INTERACTIVE}" != "true" ]] && has_tty
}

read_tty() {
    local prompt="$1"
    local __outvar="$2"
    local val=""
    if [[ -t 0 ]]; then
        printf "%b" "${prompt}"
        IFS= read -r val || val=""
    elif [[ -r /dev/tty && -w /dev/tty ]]; then
        printf "%b" "${prompt}" > /dev/tty
        IFS= read -r val < /dev/tty || val=""
    else
        printf "%b" "${prompt}"
        IFS= read -r val || val=""
    fi
    printf -v "${__outvar}" '%s' "${val}"
}

ask_input() {
    local prompt="$1"
    local default_val="$2"
    local __outvar="$3"
    if ! is_interactive; then
        printf -v "${__outvar}" '%s' "${default_val}"
        return 0
    fi
    local ans=""
    read_tty "  ${CYAN}▸${NC} ${prompt} ${DIM}[默认: ${default_val}]${NC}: " ans
    ans="${ans:-$default_val}"
    printf -v "${__outvar}" '%s' "${ans}"
}

ask_yesno() {
    local prompt="$1"
    local default_ans="${2:-y}" # y | n
    local hint="[Y/n]"
    if [[ "${default_ans}" == "n" ]]; then hint="[y/N]"; fi

    if ! is_interactive; then
        [[ "${default_ans}" == "y" ]]
        return $?
    fi

    local ans=""
    read_tty "  ${CYAN}▸${NC} ${prompt} ${DIM}${hint}${NC}: " ans
    ans="${ans:-$default_ans}"
    [[ "${ans}" =~ ^[Yy]$ ]]
}

ask_choice() {
    local prompt="$1"
    local default_num="$2"
    local max_num="$3"
    local __outvar="$4"

    if ! is_interactive; then
        printf -v "${__outvar}" '%s' "${default_num}"
        return 0
    fi

    local ans=""
    while true; do
        read_tty "  ${CYAN}▸${NC} ${prompt} ${DIM}[1-${max_num}, 默认 ${default_num}]${NC}: " ans
        ans="${ans:-$default_num}"
        if [[ "${ans}" =~ ^[0-9]+$ ]] && (( ans >= 1 && ans <= max_num )); then
            printf -v "${__outvar}" '%s' "${ans}"
            return 0
        fi
        warn "请输入 1 到 ${max_num} 之间的数字"
    done
}

# ------------------------------------------------------------------------------
# 权限与环境自动体检
# ------------------------------------------------------------------------------
check_root() {
    if [[ "${DRY_RUN}" == "true" ]]; then
        return 0
    fi
    if [[ ${EUID} -ne 0 ]]; then
        fatal "此脚本必须以 root 权限运行，请使用 'sudo $0 $*'"
    fi
}

detect_init_system() {
    if [[ -d "/run/systemd/system" ]] && command -v systemctl &>/dev/null; then
        INIT_SYSTEM="systemd"
    elif [[ -f "/etc/openwrt_release" || -x "/sbin/procd" ]] || (command -v ubus &>/dev/null && [[ -d "/etc/init.d" ]]); then
        INIT_SYSTEM="procd"
    elif command -v systemctl &>/dev/null; then
        INIT_SYSTEM="systemd"
    else
        INIT_SYSTEM="generic"
    fi
}

detect_arch() {
    local raw_arch
    raw_arch="$(uname -m)"
    case "${raw_arch}" in
        x86_64|amd64)   ARCH="amd64"; DAE_ARCH="x86_64"; MOSDNS_ARCH="amd64" ;;
        aarch64|arm64)  ARCH="arm64"; DAE_ARCH="arm64";  MOSDNS_ARCH="arm64" ;;
        armv7*|armhf)   ARCH="armv7"; DAE_ARCH="armv7";  MOSDNS_ARCH="arm-7" ;;
        *)              fatal "暂不支持的 CPU 架构: ${raw_arch} (仅支持 amd64 / arm64 / armv7)" ;;
    esac
    RAW_ARCH="${raw_arch}"
}

detect_distro() {
    DISTRO="Linux"
    if [[ -f /etc/os-release ]]; then
        DISTRO=$(grep -E '^PRETTY_NAME=' /etc/os-release 2>/dev/null | head -n1 | cut -d= -f2- | tr -d '"' || echo "Linux")
    elif [[ -f /etc/openwrt_release ]]; then
        DISTRO=$(grep -E '^DISTRIB_DESCRIPTION=' /etc/openwrt_release 2>/dev/null | head -n1 | cut -d= -f2- | tr -d "\"'" || echo "OpenWrt")
    fi
}

detect_memory_mb() {
    TOTAL_MEM_MB=0
    if [[ -r /proc/meminfo ]]; then
        local kb
        kb=$(awk '/^MemTotal:/ {print $2}' /proc/meminfo 2>/dev/null || echo 0)
        TOTAL_MEM_MB=$(( kb / 1024 ))
    fi
}

detect_nics() {
    DEFAULT_NIC=$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="dev") {print $(i+1); exit}}' || true)
    PHYSICAL_NICS=()
    local nic
    for path in /sys/class/net/*; do
        [[ -e "${path}" ]] || continue
        nic="$(basename "${path}")"
        case "${nic}" in
            lo|docker*|veth*|tailscale*|wg*|tun*|tap*|virbr*|fwbr*|fwpr*|fwln*|sit*|ip6tnl*) continue ;;
        esac
        PHYSICAL_NICS+=("${nic}")
    done
    if [[ -z "${DEFAULT_NIC}" && ${#PHYSICAL_NICS[@]} -gt 0 ]]; then
        DEFAULT_NIC="${PHYSICAL_NICS[0]}"
    fi
    if [[ -z "${DEFAULT_NIC}" ]]; then DEFAULT_NIC="eth0"; fi
}

port_in_use() {
    local port="$1"
    if command -v ss &>/dev/null; then
        ss -lnt 2>/dev/null | awk '{print $4}' | grep -qE "(:|\])${port}$"
        return $?
    elif command -v netstat &>/dev/null; then
        netstat -lnt 2>/dev/null | awk '{print $4}' | grep -qE ":${port}$"
        return $?
    fi
    return 1
}

detect_dae_config() {
    local detected_cfg=""
    if [[ "${INIT_SYSTEM}" == "systemd" ]]; then
        if systemctl is-active --quiet dae 2>/dev/null || systemctl list-unit-files dae.service &>/dev/null; then
            local exec_line
            exec_line=$(systemctl cat dae 2>/dev/null | grep -E '^ExecStart=' | tail -n 1 || true)
            if [[ -n "${exec_line}" ]]; then
                detected_cfg=$(echo "${exec_line}" | grep -oE '(-c|--config)[ =]+[^ ]+' | awk '{print $2}' || true)
            fi
        fi
    fi

    if [[ -z "${detected_cfg}" || ! -f "${detected_cfg}" ]]; then
        if [[ ! -f "/etc/daex/config.dae" && -f "/etc/dae-webui/config.dae" ]]; then
            mkdir -p "/etc/daex" 2>/dev/null || true
            cp -n "/etc/dae-webui/config.dae" "/etc/daex/config.dae" 2>/dev/null || true
        fi
        local candidates=(
            "/usr/local/etc/dae/config.dae"
            "/etc/dae/config.dae"
            "/etc/daex/config.dae"
        )
        for cand in "${candidates[@]}"; do
            if [[ -f "${cand}" ]]; then
                detected_cfg="${cand}"
                break
            fi
        done
    fi

    if [[ -z "${detected_cfg}" ]]; then
        if [[ "${INIT_SYSTEM}" == "procd" ]]; then
            detected_cfg="/etc/dae/config.dae"
        else
            detected_cfg="/usr/local/etc/dae/config.dae"
        fi
    fi
    DETECTED_CONFIG="${detected_cfg}"
}

probe_host_environment() {
    if [[ "$(uname -s)" != "Linux" ]]; then
        fatal "daeX 仅支持 Linux 操作系统！"
    fi
    detect_init_system
    detect_arch
    detect_distro
    detect_memory_mb
    detect_nics
    detect_dae_config

    KERNEL_VER="$(uname -r)"
    HAS_BTF="false"
    if [[ -f /sys/kernel/btf/vmlinux ]]; then HAS_BTF="true"; fi

    DAE_INSTALLED="false"
    if [[ -x "${CUSTOM_DAE_BIN:-$DEFAULT_DAE_BIN}" ]]; then
        DAE_INSTALLED="true"
    elif command -v dae &>/dev/null; then
        DAE_INSTALLED="true"
        DEFAULT_DAE_BIN="$(command -v dae)"
    fi

    DAEX_INSTALLED="false"
    if [[ -x "${TARGET_BIN}" ]]; then DAEX_INSTALLED="true"; fi

    MOSDNS_INSTALLED="false"
    if [[ -x "${DEFAULT_MOSDNS_BIN}" ]]; then
        MOSDNS_INSTALLED="true"
    elif command -v mosdns &>/dev/null; then
        MOSDNS_INSTALLED="true"
        DEFAULT_MOSDNS_BIN="$(command -v mosdns)"
    fi
}

print_probe_card() {
    local btf_badge="${GREEN}就绪 (/sys/kernel/btf/vmlinux)${NC}"
    if [[ "${HAS_BTF}" != "true" ]]; then btf_badge="${YELLOW}未检测到 BTF (dae 需内核开启 BTF)${NC}"; fi

    local dae_badge="${GREEN}已安装 (${CUSTOM_DAE_BIN:-$DEFAULT_DAE_BIN})${NC}"
    if [[ "${DAE_INSTALLED}" != "true" ]]; then dae_badge="${YELLOW}未安装（可在向导中一键安装）${NC}"; fi

    local daex_badge="${DIM}未安装${NC}"
    if [[ "${DAEX_INSTALLED}" == "true" ]]; then
        local cur_ver
        cur_ver="$("${TARGET_BIN}" -version 2>/dev/null | head -n1 || echo "installed")"
        daex_badge="${GREEN}已安装 (${cur_ver})${NC}"
    fi

    local mosdns_badge="${DIM}未安装（可在向导中选择安装）${NC}"
    if [[ "${MOSDNS_INSTALLED}" == "true" ]]; then
        local mos_ver
        mos_ver="$("${DEFAULT_MOSDNS_BIN}" version 2>/dev/null | head -n1 || echo "installed")"
        mosdns_badge="${GREEN}已安装 (${mos_ver})${NC}"
    fi

    local mem_hint="${GREEN}标准模式${NC}"
    if (( TOTAL_MEM_MB > 0 && TOTAL_MEM_MB <= 384 )); then
        mem_hint="${YELLOW}低内存硬件，推荐 Lite + 24MiB${NC}"
    elif (( TOTAL_MEM_MB > 0 && TOTAL_MEM_MB <= 512 )); then
        mem_hint="${CYAN}轻量硬件，推荐 Lite 规则库${NC}"
    fi

    local nics_str="${PHYSICAL_NICS[*]:-$DEFAULT_NIC}"

    echo ""
    echo -e "${CYAN}┌──────────────────────────────────────────────────────────────┐${NC}"
    echo -e "${CYAN}│${NC}  ${BOLD}daeX OS 交互式安装与运维向导${NC}                                ${CYAN}│${NC}"
    echo -e "${CYAN}├──────────────────────────────────────────────────────────────┤${NC}"
    echo -e "  • 系统平台 : ${BOLD}${DISTRO}${NC} (${ARCH})"
    echo -e "  • 内核/BTF : ${KERNEL_VER} · ${btf_badge}"
    echo -e "  • 物理内存 : ${BOLD}${TOTAL_MEM_MB} MB${NC} (${mem_hint})"
    echo -e "  • 服务引擎 : ${BOLD}${INIT_SYSTEM}${NC}"
    echo -e "  • 物理网卡 : ${BOLD}${nics_str}${NC} (默认出口: ${DEFAULT_NIC})"
    echo -e "  • dae 核心 : ${dae_badge}"
    echo -e "  • MosDNS   : ${mosdns_badge}"
    echo -e "  • daeX 面板: ${daex_badge}"
    echo -e "${CYAN}└──────────────────────────────────────────────────────────────┘${NC}"
    echo ""
}

# ------------------------------------------------------------------------------
# 默认智能参数计算 + 5 步交互式向导
# ------------------------------------------------------------------------------
apply_smart_defaults() {
    if [[ -z "${DEPLOY_ROLE}" ]]; then
        if [[ "${INIT_SYSTEM}" == "procd" ]] || (( TOTAL_MEM_MB > 0 && TOTAL_MEM_MB <= 384 )); then
            DEPLOY_ROLE="lite"
        else
            DEPLOY_ROLE="gateway"
        fi
    fi

    if [[ -z "${SELECTED_GEODATA}" ]]; then
        if [[ "${DEPLOY_ROLE}" == "lite" ]] || (( TOTAL_MEM_MB > 0 && TOTAL_MEM_MB <= 512 )); then
            SELECTED_GEODATA="lite"
        else
            SELECTED_GEODATA="full"
        fi
    fi

    if [[ -z "${SELECTED_LOW_MEM}" ]]; then
        if [[ "${DEPLOY_ROLE}" == "lite" ]]; then
            SELECTED_LOW_MEM="on"
        else
            SELECTED_LOW_MEM="auto"
        fi
    fi

    SELECTED_PORT="${CUSTOM_PORT:-$DEFAULT_PORT}"
    SELECTED_HOST="${CUSTOM_HOST:-$DEFAULT_HOST}"
    SELECTED_CONFIG="${CUSTOM_CONFIG:-$DETECTED_CONFIG}"
    SELECTED_LAN_NIC="${DEFAULT_NIC}"
    WANT_INSTALL_DAE="${INSTALL_DAE_FLAG:-false}"
    WANT_INSTALL_MOSDNS="${INSTALL_MOSDNS_FLAG:-false}"
    SELECTED_MOSDNS_MODE="${CUSTOM_MOSDNS_MODE:-dae_upstream}"
    SELECTED_MOSDNS_PORT="${CUSTOM_MOSDNS_PORT:-$DEFAULT_MOSDNS_PORT}"
    if [[ "${SELECTED_MOSDNS_MODE}" == "dae_frontend" && -z "${CUSTOM_MOSDNS_PORT}" ]]; then
        SELECTED_MOSDNS_PORT="53"
    fi
    WANT_FETCH_GEODATA="false"
}

run_interactive_wizard() {
    apply_smart_defaults
    if ! is_interactive; then
        return 0
    fi

    # Step 1: 部署形态
    echo -e "${BOLD}[1/5] 选择设备部署形态${NC}"
    echo -e "  1) 透明网关 / 旁路由 ${DIM}(Debian / Armbian / PVE 通用推荐)${NC}"
    echo -e "  2) 独立主路由模式   ${DIM}(NanoPi R2S/R5S 等双网口设备，自动开启 IP 转发)${NC}"
    echo -e "  3) 极简低内存路由   ${DIM}(OpenWrt / 256MB-512MB 路由器：24MiB 软上限 + Lite 规则库)${NC}"
    local def_role=1
    if [[ "${DEPLOY_ROLE}" == "router" ]]; then def_role=2; fi
    if [[ "${DEPLOY_ROLE}" == "lite" ]]; then def_role=3; fi
    local role_choice=""
    ask_choice "请选择部署形态" "${def_role}" 3 role_choice
    case "${role_choice}" in
        1) DEPLOY_ROLE="gateway"; SELECTED_LOW_MEM="auto" ;;
        2) DEPLOY_ROLE="router";  SELECTED_LOW_MEM="auto" ;;
        3) DEPLOY_ROLE="lite";    SELECTED_LOW_MEM="on"; SELECTED_GEODATA="lite" ;;
    esac
    echo ""

    # Step 2: dae 核心、MosDNS 服务与 GeoData 规则库
    echo -e "${BOLD}[2/5] 底层 dae 核心、MosDNS 服务与 GeoData 规则库${NC}"
    if [[ "${DAE_INSTALLED}" != "true" ]]; then
        if ask_yesno "当前未检测到 dae 核心，是否自动下载并安装官方最新 dae?" "y"; then
            WANT_INSTALL_DAE="true"
        fi
    else
        info "已检测到 dae 核心，跳过重复安装"
    fi

    if [[ "${MOSDNS_INSTALLED}" != "true" ]]; then
        if ask_yesno "是否同时安装并配置 MosDNS v5 DNS 分流与缓存服务?" "n"; then
            WANT_INSTALL_MOSDNS="true"
        fi
    else
        info "已检测到 MosDNS 服务 (${DEFAULT_MOSDNS_BIN})"
        if ask_yesno "是否重新生成/更新 MosDNS 系统服务配置?" "n"; then
            WANT_INSTALL_MOSDNS="true"
        fi
    fi

    if [[ "${WANT_INSTALL_MOSDNS}" == "true" ]]; then
        echo -e "  1) 作为 dae DNS 上游 ${DIM}(监听 5335，由 MosDNS 统一分流并自动防回环)${NC}"
        echo -e "  2) 本地 :53 缓存前端 ${DIM}(监听 53，未命中交由 dae 内核透明分流)${NC}"
        echo -e "  3) 独立运行模式      ${DIM}(仅部署 MosDNS，不修改 config.dae)${NC}"
        local def_mos_mode=1
        if [[ "${SELECTED_MOSDNS_MODE}" == "dae_frontend" ]]; then def_mos_mode=2; fi
        if [[ "${SELECTED_MOSDNS_MODE}" == "standalone" ]]; then def_mos_mode=3; fi
        local mos_mode_choice=""
        ask_choice "选择 MosDNS 与 dae 整合模式" "${def_mos_mode}" 3 mos_mode_choice
        case "${mos_mode_choice}" in
            1) SELECTED_MOSDNS_MODE="dae_upstream"; SELECTED_MOSDNS_PORT="5335" ;;
            2) SELECTED_MOSDNS_MODE="dae_frontend"; SELECTED_MOSDNS_PORT="53" ;;
            3) SELECTED_MOSDNS_MODE="standalone";   SELECTED_MOSDNS_PORT="5335" ;;
        esac
        ask_input "MosDNS 监听端口" "${SELECTED_MOSDNS_PORT}" SELECTED_MOSDNS_PORT
    fi

    echo -e "  1) 完整版 Full ${DIM}(~28 MB，全量规则，适合 ≥1GB 内存设备)${NC}"
    echo -e "  2) 精简版 Lite ${DIM}(~1.5 MB，保留 CN/AI/主流分流，大幅降低 256MB-512MB 重载峰值)${NC}"
    local def_geo=1
    if [[ "${SELECTED_GEODATA}" == "lite" ]]; then def_geo=2; fi
    local geo_choice=""
    ask_choice "选择 GeoData 规则库规格" "${def_geo}" 2 geo_choice
    if [[ "${geo_choice}" == "2" ]]; then SELECTED_GEODATA="lite"; else SELECTED_GEODATA="full"; fi

    if [[ ! -f "/usr/local/share/dae/geoip.dat" || ! -f "/usr/local/share/dae/geosite.dat" ]]; then
        if ask_yesno "未检测到本地 GeoData 文件，是否立即下载 ${SELECTED_GEODATA} 规则库?" "y"; then
            WANT_FETCH_GEODATA="true"
        fi
    elif ask_yesno "是否顺手按 [${SELECTED_GEODATA}] 规格刷新本地 GeoData 规则库?" "n"; then
        WANT_FETCH_GEODATA="true"
    fi
    echo ""

    # Step 3: 控制台端口与内存限制
    echo -e "${BOLD}[3/5] 控制台监听端口与内存模式${NC}"
    echo -e "  1) 9091 端口 ${DIM}(通用默认，避免与宿主机 80 端口冲突)${NC}"
    echo -e "  2) 80 端口   ${DIM}(daeX OS 专机模式，浏览器输入 IP 直接打开免输端口)${NC}"
    echo -e "  3) 自定义端口"
    local port_choice=""
    local def_port_choice=1
    if [[ "${SELECTED_PORT}" == "80" ]]; then def_port_choice=2; fi
    while true; do
        ask_choice "选择控制台监听端口" "${def_port_choice}" 3 port_choice
        case "${port_choice}" in
            1) SELECTED_PORT="9091" ;;
            2) SELECTED_PORT="80" ;;
            3) ask_input "请输入自定义端口号 (1-65535)" "${SELECTED_PORT}" SELECTED_PORT ;;
        esac
        if ! [[ "${SELECTED_PORT}" =~ ^[0-9]+$ ]] || (( SELECTED_PORT < 1 || SELECTED_PORT > 65535 )); then
            warn "端口号无效: ${SELECTED_PORT}"
            continue
        fi
        if port_in_use "${SELECTED_PORT}" && [[ "${DAEX_INSTALLED}" != "true" ]]; then
            warn "检测到端口 ${SELECTED_PORT} 当前已被其他进程占用！"
            if ask_yesno "仍坚持使用端口 ${SELECTED_PORT} 吗?" "n"; then
                break
            fi
        else
            break
        fi
    done

    echo -e "  内存模式: 1) auto (自动≤384MB启用24MiB，否则48MiB)  2) on (强制24MiB低内存)  3) off (标准48MiB)"
    local def_mem=1
    if [[ "${SELECTED_LOW_MEM}" == "on" ]]; then def_mem=2; fi
    if [[ "${SELECTED_LOW_MEM}" == "off" ]]; then def_mem=3; fi
    local mem_choice=""
    ask_choice "选择 Go 运行时内存模式" "${def_mem}" 3 mem_choice
    case "${mem_choice}" in
        1) SELECTED_LOW_MEM="auto" ;;
        2) SELECTED_LOW_MEM="on" ;;
        3) SELECTED_LOW_MEM="off" ;;
    esac
    echo ""

    # Step 4: 配置文件与网卡绑定
    echo -e "${BOLD}[4/5] 关联 dae 配置文件与局域网接口${NC}"
    if [[ -f "${SELECTED_CONFIG}" ]]; then
        info "已发现现有配置文件: ${BOLD}${SELECTED_CONFIG}${NC}（安装不会覆盖已有配置）"
        if ask_yesno "是否改用其他配置文件路径?" "n"; then
            ask_input "请输入 config.dae 路径" "${SELECTED_CONFIG}" SELECTED_CONFIG
        fi
    else
        ask_input "初始 config.dae 创建路径" "${SELECTED_CONFIG}" SELECTED_CONFIG
        if [[ ${#PHYSICAL_NICS[@]} -gt 1 ]]; then
            echo -e "  检测到多个物理网卡，请选择用于透明代理的 ${BOLD}lan_interface${NC}:"
            local idx=1
            local def_nic_idx=1
            for nic in "${PHYSICAL_NICS[@]}"; do
                local tag=""
                if [[ "${nic}" == "${DEFAULT_NIC}" ]]; then
                    tag=" ${DIM}(默认路由口)${NC}"
                    def_nic_idx=${idx}
                fi
                echo -e "    ${idx}) ${nic}${tag}"
                idx=$((idx + 1))
            done
            local nic_choice=""
            ask_choice "选择 lan_interface 网卡" "${def_nic_idx}" "${#PHYSICAL_NICS[@]}" nic_choice
            SELECTED_LAN_NIC="${PHYSICAL_NICS[$((nic_choice - 1))]}"
        else
            ask_input "局域网透明代理网卡 (lan_interface)" "${DEFAULT_NIC}" SELECTED_LAN_NIC
        fi
    fi
    echo ""

    # Step 5: 确认安装清单
    echo -e "${BOLD}[5/5] 确认安装配置清单${NC}"
    echo -e "${CYAN}┌──────────────────────────────────────────────────────────────┐${NC}"
    echo -e "  • 部署形态   : ${BOLD}${DEPLOY_ROLE}${NC} (${INIT_SYSTEM})"
    echo -e "  • 监听地址   : ${BOLD}http://$(get_local_ip):${SELECTED_PORT}${NC}"
    echo -e "  • 内存策略   : ${BOLD}-low-mem ${SELECTED_LOW_MEM}${NC}"
    echo -e "  • 规则库规格 : ${BOLD}${SELECTED_GEODATA}${NC} (立即拉取: ${WANT_FETCH_GEODATA})"
    echo -e "  • 自动装 dae : ${BOLD}${WANT_INSTALL_DAE}${NC}"
    echo -e "  • MosDNS 服务: ${BOLD}${WANT_INSTALL_MOSDNS}${NC} ${DIM}(模式: ${SELECTED_MOSDNS_MODE}, 端口: ${SELECTED_MOSDNS_PORT})${NC}"
    echo -e "  • 配置文件   : ${BOLD}${SELECTED_CONFIG}${NC} (LAN: ${SELECTED_LAN_NIC})"
    echo -e "${CYAN}└──────────────────────────────────────────────────────────────┘${NC}"
    echo ""

    if ! ask_yesno "确认按以上参数开始安装?" "y"; then
        info "已取消安装，未对系统做任何修改。"
        exit 0
    fi
}

# 已安装时的交互式运维菜单
run_installed_menu() {
    echo -e "${BOLD}检测到本机已安装 daeX，请选择操作:${NC}"
    echo -e "  1) 在线升级 daeX 到最新版本 ${DIM}(保留全部现有配置)${NC}"
    echo -e "  2) 重新运行交互向导 ${DIM}(修改端口 / 内存策略 / 规则库)${NC}"
    echo -e "  3) 一键切换 GeoData 规则库 ${DIM}(Full ~28MB ↔ Lite ~1.5MB)${NC}"
    echo -e "  4) 运行系统环境自检 ${DIM}(doctor)${NC}"
    echo -e "  5) 重启 daeX 服务并查看状态"
    echo -e "  6) 安装 / 配置 MosDNS 服务 ${DIM}(v5 分流与缓存，联动 dae)${NC}"
    echo -e "  7) 卸载 daeX"
    echo -e "  8) 退出"
    local choice=""
    ask_choice "请选择维护操作" 1 8 choice
    case "${choice}" in
        1)
            COMMAND="update"
            NON_INTERACTIVE="true"
            ;;
        2)
            COMMAND="install"
            ;;
        3)
            echo -e "  1) 完整版 Full (~28MB)   2) 精简低内存版 Lite (~1.5MB)"
            local g_c=""
            ask_choice "选择要切换的 GeoData 规格" 2 2 g_c
            if [[ "${g_c}" == "2" ]]; then SELECTED_GEODATA="lite"; else SELECTED_GEODATA="full"; fi
            download_geodata_profile "${SELECTED_GEODATA}"
            persist_geodata_profile "$(dirname "${DETECTED_CONFIG}")" "${SELECTED_GEODATA}"
            service_action dae reload || true
            success "GeoData 已切换为 [${SELECTED_GEODATA}] 并通知 dae 重载！"
            exit 0
            ;;
        4)
            run_doctor_cmd
            exit 0
            ;;
        5)
            service_action "${APP_NAME}" restart
            service_status "${APP_NAME}"
            exit 0
            ;;
        6)
            apply_smart_defaults
            WANT_INSTALL_MOSDNS="true"
            echo -e "  1) 作为 dae DNS 上游 (端口 5335)   2) 本地 :53 缓存前端   3) 独立模式"
            local m_c=""
            ask_choice "选择 MosDNS 整合模式" 1 3 m_c
            case "${m_c}" in
                1) SELECTED_MOSDNS_MODE="dae_upstream"; SELECTED_MOSDNS_PORT="5335" ;;
                2) SELECTED_MOSDNS_MODE="dae_frontend"; SELECTED_MOSDNS_PORT="53" ;;
                3) SELECTED_MOSDNS_MODE="standalone";   SELECTED_MOSDNS_PORT="5335" ;;
            esac
            ask_input "MosDNS 监听端口" "${SELECTED_MOSDNS_PORT}" SELECTED_MOSDNS_PORT
            install_mosdns_service
            service_status "${DEFAULT_MOSDNS_SERVICE}"
            exit 0
            ;;
        7)
            do_uninstall
            exit 0
            ;;
        8)
            exit 0
            ;;
    esac
}

# ------------------------------------------------------------------------------
# 服务与下载核心逻辑（双底座 systemd + OpenWrt procd）
# ------------------------------------------------------------------------------
service_action() {
    local svc="$1"
    local act="$2"
    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        if [[ -x "/etc/init.d/${svc}" ]]; then "/etc/init.d/${svc}" "${act}"; fi
    else
        systemctl "${act}" "${svc}"
    fi
}

service_is_active() {
    local svc="$1"
    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        pidof "${svc}" &>/dev/null
    else
        systemctl is-active --quiet "${svc}"
    fi
}

service_status() {
    local svc="$1"
    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        if pidof "${svc}" &>/dev/null; then
            success "${svc} 正在运行 (PID: $(pidof "${svc}"))"
        else
            warn "${svc} 当前未运行"
        fi
    else
        systemctl --no-pager -l status "${svc}" || true
    fi
}

service_logs() {
    local svc="$1"
    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        logread -f -e "${svc}"
    else
        journalctl -u "${svc}" -f -n 50
    fi
}

get_local_ip() {
    local ip
    ip=$(ip -4 route get 1.1.1.1 2>/dev/null | grep -oE 'src [0-9.]+' | awk '{print $2}' || true)
    if [[ -z "${ip}" ]]; then ip=$(hostname -I 2>/dev/null | awk '{print $1}' || true); fi
    if [[ -z "${ip}" ]]; then ip="127.0.0.1"; fi
    echo "${ip}"
}

download_with_mirrors() {
    local dest="$1"
    shift
    local url
    for url in "$@"; do
        info "正在下载: ${url}"
        if command -v curl &>/dev/null; then
            if curl -fL --connect-timeout 10 --max-time 180 --progress-bar "${url}" -o "${dest}"; then
                if [[ -s "${dest}" ]]; then return 0; fi
            fi
        elif command -v wget &>/dev/null; then
            if wget -q -T 180 --show-progress "${url}" -O "${dest}"; then
                if [[ -s "${dest}" ]]; then return 0; fi
            fi
        else
            fatal "系统缺少 curl 或 wget，无法执行在线下载！"
        fi
        warn "当前源下载失败，尝试下一个镜像源..."
    done
    return 1
}

create_default_dae_config() {
    local target="$1"
    local lan_if="${2:-$DEFAULT_NIC}"
    local dir
    dir="$(dirname "${target}")"
    mkdir -p "${dir}"

    if [[ ! -f "${target}" ]]; then
        info "正在初始化默认 dae 配置文件: ${target} (lan_interface: ${lan_if})"
        cat <<EOF > "${target}"
# dae 配置文件 (由 daeX 交互式安装向导生成)
global {
    lan_interface: ${lan_if}
    wan_interface: auto
    auto_config_kernel_parameter: true
    log_level: info
    tcp_check_url: 'http://cp.cloudflare.com'
}

node {
}

group {
    proxy {
        policy: min_moving_avg
    }
}

routing {
    pname(NetworkManager, systemd-resolved, dnsmasq) -> must_direct
    dip(224.0.0.0/3, 'ff00::/8') -> direct
    dip(geoip:private) -> direct
    fallback: proxy
}
EOF
        chmod 0600 "${target}"
        success "已生成初始配置文件: ${target}"
    fi
}

install_dae_core() {
    info "正在从官方 Release 下载最新 dae 核心 (${DAE_ARCH})..."
    local tmp_dir
    tmp_dir="$(mktemp -d)"
    local zip_name="dae-linux-${DAE_ARCH}.zip"
    if ! download_with_mirrors "${tmp_dir}/${zip_name}" \
        "https://github.com/${DAE_REPO}/releases/latest/download/${zip_name}" \
        "https://ghfast.top/https://github.com/${DAE_REPO}/releases/latest/download/${zip_name}"; then
        rm -rf "${tmp_dir}"
        warn "dae 核心自动下载失败，你仍可稍后在 daeX 控制台「运维更新」中手动上传或在线安装。"
        return 0
    fi

    if command -v unzip &>/dev/null; then
        unzip -qo "${tmp_dir}/${zip_name}" -d "${tmp_dir}"
        local bin_found
        bin_found=$(find "${tmp_dir}" -maxdepth 2 -type f -name "dae-linux-*" | head -n1 || true)
        if [[ -n "${bin_found}" ]]; then
            install -m 755 "${bin_found}" "${DEFAULT_DAE_BIN}"
            success "dae 核心已安装至 ${DEFAULT_DAE_BIN} ($("${DEFAULT_DAE_BIN}" --version 2>/dev/null | head -n1 || true))"
        fi
    else
        warn "未找到 unzip 命令，无法解压 ${zip_name}，请安装 unzip 后重试或通过控制台上传。"
    fi
    rm -rf "${tmp_dir}"
}

install_mosdns_service() {
    local mos_dir="/usr/local/etc/mosdns"
    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        mos_dir="/etc/mosdns"
    fi
    local mos_work="/var/lib/mosdns"
    local mos_cfg="${mos_dir}/config.yaml"
    local mos_port="${SELECTED_MOSDNS_PORT:-5335}"
    local mos_mode="${SELECTED_MOSDNS_MODE:-dae_upstream}"

    if [[ "${MOSDNS_INSTALLED}" != "true" ]]; then
        info "正在从官方 Release 下载最新 MosDNS v5 (${MOSDNS_ARCH})..."
        local tmp_dir
        tmp_dir="$(mktemp -d)"
        local zip_name="mosdns-linux-${MOSDNS_ARCH}.zip"
        if ! download_with_mirrors "${tmp_dir}/${zip_name}" \
            "https://github.com/${MOSDNS_REPO}/releases/latest/download/${zip_name}" \
            "https://ghfast.top/https://github.com/${MOSDNS_REPO}/releases/latest/download/${zip_name}"; then
            rm -rf "${tmp_dir}"
            warn "MosDNS 自动下载失败，你仍可稍后在 daeX 控制台「域名解析」页面中一键安装。"
            return 0
        fi

        if command -v unzip &>/dev/null; then
            unzip -qo "${tmp_dir}/${zip_name}" -d "${tmp_dir}"
            local bin_found
            bin_found=$(find "${tmp_dir}" -maxdepth 2 -type f -name "mosdns" | head -n1 || true)
            if [[ -n "${bin_found}" ]]; then
                install -m 755 "${bin_found}" "${DEFAULT_MOSDNS_BIN}"
                MOSDNS_INSTALLED="true"
                success "MosDNS 核心已安装至 ${DEFAULT_MOSDNS_BIN} ($("${DEFAULT_MOSDNS_BIN}" version 2>/dev/null | head -n1 || true))"
            fi
        else
            warn "未找到 unzip 命令，无法解压 ${zip_name}，请安装 unzip 后重试或在控制台一键安装。"
            rm -rf "${tmp_dir}"
            return 0
        fi
        rm -rf "${tmp_dir}"
    fi

    mkdir -p "${mos_dir}/rules" "${mos_dir}/data" "${mos_work}" /var/log
    for rf in whitelist.txt blocklist.txt greylist.txt ddnslist.txt hosts.txt redirect.txt ptrlist.txt streaming.txt; do
        if [[ ! -f "${mos_dir}/rules/${rf}" ]]; then
            echo "# MosDNS Rules (${rf})" > "${mos_dir}/rules/${rf}"
        fi
    done

    if [[ ! -f "${mos_cfg}" ]]; then
        info "正在生成初始 MosDNS 配置文件: ${mos_cfg} (模式: ${mos_mode}, 端口: ${mos_port})"
        cat <<EOF > "${mos_cfg}"
# MosDNS v5 初始配置 (由 daeX 安装向导生成，可在 daeX 控制台「域名解析」可视化管理)
log:
  level: info
  file: "/var/log/mosdns.log"

api:
  http: "${DEFAULT_MOSDNS_API}"

plugins:
  - tag: lazy_cache
    type: cache
    args:
      size: 8192
      lazy_cache_ttl: 86400
      dump_file: "${mos_work}/cache.dump"
      dump_interval: 3600

  - tag: forward_local
    type: forward
    args:
      concurrent: 2
      upstreams:
        - addr: "https://223.5.5.5/dns-query"
        - addr: "https://1.12.12.12/dns-query"

  - tag: forward_remote
    type: forward
    args:
      concurrent: 2
      upstreams:
        - addr: "https://1.1.1.1/dns-query"
        - addr: "https://8.8.8.8/dns-query"

  - tag: main_sequence
    type: sequence
    args:
      - exec: metrics_collector all
      - matches: qtype 65
        exec: metrics_collector blocked
      - matches: qtype 65
        exec: reject 0
      - exec: \$lazy_cache
      - matches: has_resp
        exec: query_summary cached
      - matches: has_resp
        exec: accept
      - exec: \$forward_local
      - exec: query_summary local
      - exec: accept

  - tag: udp_server
    type: udp_server
    args:
      entry: main_sequence
      listen: ":${mos_port}"

  - tag: tcp_server
    type: tcp_server
    args:
      entry: main_sequence
      listen: ":${mos_port}"
EOF
        chmod 0644 "${mos_cfg}"
    else
        info "已检测到现有 MosDNS 配置: ${mos_cfg}（保留原配置，不覆盖）"
    fi

    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        cat <<EOF > "/etc/init.d/${DEFAULT_MOSDNS_SERVICE}"
#!/bin/sh /etc/rc.common
START=95
STOP=15
USE_PROCD=1

start_service() {
	mkdir -p "${mos_dir}/rules" "${mos_dir}/data" "${mos_work}"
	procd_open_instance mosdns
	procd_set_param command ${DEFAULT_MOSDNS_BIN} start -c ${mos_cfg} -d ${mos_work}
	procd_set_param respawn 3600 5 5
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_set_param limits nofile="65536 65536"
	procd_close_instance
}

reload_service() {
	stop
	start
}
EOF
        chmod 0755 "/etc/init.d/${DEFAULT_MOSDNS_SERVICE}"
    else
        cat <<EOF > "/etc/systemd/system/${DEFAULT_MOSDNS_SERVICE}.service"
[Unit]
Description=MosDNS v5 Plug-in DNS Forwarder & Splitter (managed by daeX)
After=network-online.target ${DEFAULT_DAE_SERVICE}.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=${DEFAULT_MOSDNS_BIN} start -c ${mos_cfg} -d ${mos_work}
Restart=on-failure
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
        chmod 0644 "/etc/systemd/system/${DEFAULT_MOSDNS_SERVICE}.service"
        systemctl daemon-reload
    fi

    if [[ "${NO_START}" != "true" ]]; then
        service_action "${DEFAULT_MOSDNS_SERVICE}" enable || true
        if service_action "${DEFAULT_MOSDNS_SERVICE}" restart; then
            success "MosDNS 服务已启动并设为开机自启 (监听 :${mos_port}, API ${DEFAULT_MOSDNS_API})"
        else
            warn "MosDNS 服务启动异常，请在 daeX 控制台「域名解析 -> 执行日志」排查。"
        fi
    fi
}

download_geodata_profile() {
    local profile="$1"
    local share_dir="/usr/local/share/dae"
    mkdir -p "${share_dir}"
    info "正在拉取 GeoData 规则库 (规格: ${profile})..."

    if [[ "${profile}" == "lite" ]]; then
        download_with_mirrors "${share_dir}/geoip.dat.tmp" \
            "https://testingcf.jsdelivr.net/gh/Loyalsoldier/geoip@release/geoip-only-cn-private.dat" \
            "https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/geoip-only-cn-private.dat" \
            "https://github.com/Loyalsoldier/geoip/releases/latest/download/geoip-only-cn-private.dat" \
            && mv -f "${share_dir}/geoip.dat.tmp" "${share_dir}/geoip.dat" || warn "geoip.dat (lite) 下载失败"

        download_with_mirrors "${share_dir}/geosite.dat.tmp" \
            "https://testingcf.jsdelivr.net/gh/v2fly/domain-list-community@release/dlc.dat" \
            "https://cdn.jsdelivr.net/gh/v2fly/domain-list-community@release/dlc.dat" \
            "https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat" \
            && mv -f "${share_dir}/geosite.dat.tmp" "${share_dir}/geosite.dat" || warn "geosite.dat (lite) 下载失败"
    else
        download_with_mirrors "${share_dir}/geoip.dat.tmp" \
            "https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geoip.dat" \
            "https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geoip.dat" \
            "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat" \
            && mv -f "${share_dir}/geoip.dat.tmp" "${share_dir}/geoip.dat" || warn "geoip.dat (full) 下载失败"

        download_with_mirrors "${share_dir}/geosite.dat.tmp" \
            "https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat" \
            "https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat" \
            "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat" \
            && mv -f "${share_dir}/geosite.dat.tmp" "${share_dir}/geosite.dat" || warn "geosite.dat (full) 下载失败"
    fi
}

persist_geodata_profile() {
    local cfg_dir="$1"
    local profile="$2"
    mkdir -p "${cfg_dir}/data"
    chmod 0700 "${cfg_dir}/data" 2>/dev/null || true
    cat <<EOF > "${cfg_dir}/data/geodata_profile.json"
{
  "profile": "${profile}",
  "updatedAt": "$(date '+%Y-%m-%d %H:%M:%S')"
}
EOF
    chmod 0600 "${cfg_dir}/data/geodata_profile.json" 2>/dev/null || true
}

install_binary() {
    info "准备安装 daeX 主程序..."
    local script_dir
    script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

    for candidate in "${script_dir}/bin/daex" "${script_dir}/daex"; do
        if [[ -f "${candidate}" ]]; then
            info "使用本地已编译二进制: ${candidate}"
            install -m 755 "${candidate}" "${TARGET_BIN}"
            rm -f "${INSTALL_BIN_DIR}/dae-webui" 2>/dev/null || true
            return 0
        fi
    done

    if [[ -f "${script_dir}/backend/main.go" && -f "${script_dir}/frontend/package.json" ]]; then
        if command -v go &>/dev/null && command -v pnpm &>/dev/null; then
            info "检测到完整源码与 Go/pnpm 工具链，正在本地编译..."
            (
                cd "${script_dir}/frontend" && pnpm install --frozen-lockfile && pnpm build
                cd "${script_dir}/backend" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(date +%Y%m%d-%H%M)" -o "${script_dir}/bin/daex" .
            )
            install -m 755 "${script_dir}/bin/daex" "${TARGET_BIN}"
            rm -f "${INSTALL_BIN_DIR}/dae-webui" 2>/dev/null || true
            success "编译并安装完成: ${TARGET_BIN}"
            return 0
        fi
    fi

    local release_tag="${SPECIFIED_VERSION:-latest}"
    local tmp_dir
    tmp_dir="$(mktemp -d)"
    local base_url="https://github.com/${GITHUB_REPO}/releases/latest/download/daex-linux-${ARCH}.tar.gz"
    if [[ "${release_tag}" != "latest" ]]; then
        base_url="https://github.com/${GITHUB_REPO}/releases/download/${release_tag}/daex-linux-${ARCH}.tar.gz"
    fi

    if download_with_mirrors "${tmp_dir}/archive.tar.gz" \
        "${base_url}" \
        "https://ghfast.top/${base_url}" \
        "https://mirror.ghproxy.com/${base_url}"; then
        if tar -ztf "${tmp_dir}/archive.tar.gz" &>/dev/null; then
            tar -zxf "${tmp_dir}/archive.tar.gz" -C "${tmp_dir}"
            if [[ -f "${tmp_dir}/daex" ]]; then install -m 755 "${tmp_dir}/daex" "${TARGET_BIN}"; fi
            rm -f "${INSTALL_BIN_DIR}/dae-webui" 2>/dev/null || true
            rm -rf "${tmp_dir}"
            success "预编译二进制已安装至: ${TARGET_BIN}"
            return 0
        fi
    fi

    rm -rf "${tmp_dir}"
    fatal "无法获取或编译 daeX 二进制，请检查网络或在源码目录运行 'make deploy'！"
}

configure_service() {
    local listen_addr="${SELECTED_HOST}:${SELECTED_PORT}"
    local cfg_path="${SELECTED_CONFIG}"
    local dae_bin="${CUSTOM_DAE_BIN:-$DEFAULT_DAE_BIN}"
    local dae_service="${CUSTOM_DAE_SERVICE:-$DEFAULT_DAE_SERVICE}"
    local backup_dir="${CUSTOM_BACKUP_DIR:-$BACKUP_BASE_DIR}"

    if [[ ! -f "${cfg_path}" ]]; then
        create_default_dae_config "${cfg_path}" "${SELECTED_LAN_NIC}"
    fi
    mkdir -p "${backup_dir}"
    chmod 0700 "${backup_dir}" 2>/dev/null || true
    persist_geodata_profile "$(dirname "${cfg_path}")" "${SELECTED_GEODATA}"

    # 独立主路由模式下确保开启内核 IPv4 转发
    if [[ "${DEPLOY_ROLE}" == "router" ]]; then
        sysctl -w net.ipv4.ip_forward=1 &>/dev/null || true
        if [[ -d /etc/sysctl.d ]]; then
            echo "net.ipv4.ip_forward = 1" > /etc/sysctl.d/99-daex-forward.conf
        fi
    fi

    local allow_system_arg=""
    if [[ "${cfg_path}" == /usr/local/etc/dae/* || "${cfg_path}" == "/usr/local/etc/dae" || "${cfg_path}" == /etc/dae/* ]]; then
        allow_system_arg=" -allow-system-config"
    fi

    local mem_limit="48MiB"
    local gogc_val="50"
    if [[ "${SELECTED_LOW_MEM}" == "on" ]] || { [[ "${SELECTED_LOW_MEM}" == "auto" ]] && (( TOTAL_MEM_MB > 0 && TOTAL_MEM_MB <= 384 )); }; then
        mem_limit="24MiB"
        gogc_val="30"
    fi

    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        info "正在生成 OpenWrt procd 启动脚本: ${PROCD_INIT_FILE}"
        cat <<EOF > "${PROCD_INIT_FILE}"
#!/bin/sh /etc/rc.common
START=99
STOP=15
USE_PROCD=1

start_service() {
	mkdir -p "$(dirname "${cfg_path}")" "${backup_dir}"
	procd_open_instance daex
	procd_set_param command ${TARGET_BIN} -listen ${listen_addr} -dae-config ${cfg_path} -dae-bin ${dae_bin} -dae-service ${dae_service} -low-mem ${SELECTED_LOW_MEM} -backup-dir ${backup_dir}${allow_system_arg}
	procd_set_param env GOMEMLIMIT=${mem_limit} GOGC=${gogc_val}
	procd_set_param respawn 3600 5 5
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_set_param limits nofile="4096 4096"
	procd_close_instance
}

reload_service() {
	stop
	start
}
EOF
        chmod 0755 "${PROCD_INIT_FILE}"
        success "OpenWrt procd 服务脚本已写入"
        return 0
    fi

    # 清理旧版 dae-webui.service 防止端口冲突
    if systemctl is-active --quiet dae-webui 2>/dev/null; then
        systemctl stop dae-webui 2>/dev/null || true
        systemctl disable dae-webui 2>/dev/null || true
    fi
    rm -f "/etc/systemd/system/dae-webui.service" 2>/dev/null || true

    info "正在生成 systemd 服务文件: ${SYSTEMD_SERVICE_FILE}"
    cat <<EOF > "${SYSTEMD_SERVICE_FILE}"
[Unit]
Description=${APP_DESC}
After=network-online.target ${dae_service}.service
Wants=network-online.target

[Service]
Type=simple
User=root
Environment="GOMEMLIMIT=${mem_limit}"
Environment="GOGC=${gogc_val}"
WorkingDirectory=$(dirname "${cfg_path}")
ExecStart=${TARGET_BIN} -listen ${listen_addr} -dae-config ${cfg_path} -dae-bin ${dae_bin} -dae-service ${dae_service} -low-mem ${SELECTED_LOW_MEM} -backup-dir ${backup_dir}${allow_system_arg}
Restart=on-failure
RestartSec=3
PrivateTmp=true
ProtectHome=true
MemoryMax=128M
LimitNOFILE=4096

[Install]
WantedBy=multi-user.target
EOF
    chmod 0644 "${SYSTEMD_SERVICE_FILE}"
    systemctl daemon-reload
    success "systemd 服务文件已配置完成 (GOMEMLIMIT=${mem_limit}, GOGC=${gogc_val})"
}

start_and_verify_service() {
    info "启动并启用 ${APP_NAME} 服务 (${INIT_SYSTEM})..."
    service_action "${APP_NAME}" enable || true
    service_action "${APP_NAME}" restart

    local i=0
    local healthy="false"
    while (( i < 6 )); do
        sleep 1
        if command -v curl &>/dev/null && curl -sf "http://127.0.0.1:${SELECTED_PORT}/api/health" >/dev/null 2>&1; then
            healthy="true"
            break
        elif service_is_active "${APP_NAME}"; then
            healthy="true"
            break
        fi
        i=$((i + 1))
    done

    if [[ "${healthy}" == "true" ]]; then
        success "${APP_NAME} 服务已成功运行并通过健康检查！"
    else
        error "${APP_NAME} 启动异常，最近日志如下:"
        if [[ "${INIT_SYSTEM}" == "procd" ]]; then
            logread -e "${APP_NAME}" -l 20 || true
        else
            journalctl -u "${APP_NAME}" -n 20 --no-pager || true
        fi
        fatal "请检查上方日志排查启动错误！"
    fi
}

show_welcome_banner() {
    local host_ip
    host_ip="$(get_local_ip)"
    local url="http://${host_ip}:${SELECTED_PORT}"
    if [[ "${SELECTED_PORT}" == "80" ]]; then url="http://${host_ip}"; fi

    echo ""
    echo -e "${GREEN}================================================================${NC}"
    echo -e "${GREEN}${BOLD}       🎉 daeX OS 安装与部署已成功完成！${NC}"
    echo -e "${GREEN}================================================================${NC}"
    echo ""
    echo -e "  🌐 ${BOLD}控制台访问地址${NC} : ${CYAN}${url}${NC}"
    echo -e "  🔑 ${BOLD}初始登录账户${NC}   : ${YELLOW}admin${NC}"
    echo -e "  🔒 ${BOLD}初始登录密码${NC}   : ${YELLOW}admin123${NC} ${DIM}(首次登录后请及时修改)${NC}"
    echo -e "  📄 ${BOLD}关联配置文件${NC}   : ${BLUE}${SELECTED_CONFIG}${NC}"
    echo -e "  🧠 ${BOLD}运行内存策略${NC}   : ${BLUE}-low-mem ${SELECTED_LOW_MEM} · GeoData ${SELECTED_GEODATA}${NC}"
    if [[ "${MOSDNS_INSTALLED}" == "true" ]]; then
        echo -e "  🌐 ${BOLD}MosDNS 服务${NC}    : ${BLUE}${DEFAULT_MOSDNS_SERVICE} (${SELECTED_MOSDNS_MODE}, :${SELECTED_MOSDNS_PORT})${NC}"
    fi
    echo -e "  ⚙️  ${BOLD}宿主机服务引擎${NC} : ${BLUE}${INIT_SYSTEM}${NC}"
    echo ""
    echo -e "${BOLD}常用运维命令:${NC}"
    if [[ "${INIT_SYSTEM}" == "procd" ]]; then
        echo -e "  • 重启控制台: ${CYAN}/etc/init.d/${APP_NAME} restart${NC}"
        echo -e "  • 查看日志  : ${CYAN}logread -f -e ${APP_NAME}${NC}"
    else
        echo -e "  • 查看状态  : ${CYAN}systemctl status ${APP_NAME}${NC}"
        echo -e "  • 重启控制台: ${CYAN}systemctl restart ${APP_NAME}${NC}"
        echo -e "  • 查看日志  : ${CYAN}journalctl -u ${APP_NAME} -f${NC}"
    fi
    echo -e "  • 交互维护  : ${CYAN}sudo $0${NC}  ${DIM}(支持 status / restart / logs / doctor / uninstall)${NC}"
    echo ""
    echo -e "${GREEN}================================================================${NC}"
}

run_doctor_cmd() {
    local local_dir
    local_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    if [[ -f "${local_dir}/scripts/doctor.sh" ]]; then
        exec "${local_dir}/scripts/doctor.sh"
    elif [[ -f "${local_dir}/doctor.sh" ]]; then
        exec "${local_dir}/doctor.sh"
    else
        probe_host_environment
        print_probe_card
        service_status "${APP_NAME}"
    fi
}

do_uninstall() {
    local script_dir
    script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    if [[ -f "${script_dir}/uninstall.sh" && "${INIT_SYSTEM}" == "systemd" ]]; then
        local args=()
        if [[ "${NON_INTERACTIVE}" == "true" ]]; then args+=("-y"); fi
        if [[ -n "${PURGE_FLAG}" ]]; then args+=("${PURGE_FLAG}"); fi
        exec "${script_dir}/uninstall.sh" "${args[@]}"
    fi

    check_root
    warn "即将卸载 ${APP_NAME} 服务及二进制程序！"
    if ! ask_yesno "确认继续卸载?" "n"; then
        info "操作已取消"
        exit 0
    fi

    service_action "${APP_NAME}" stop 2>/dev/null || true
    service_action "${APP_NAME}" disable 2>/dev/null || true
    rm -f "${SYSTEMD_SERVICE_FILE}" "${PROCD_INIT_FILE}" "${TARGET_BIN}"
    [[ "${INIT_SYSTEM}" == "systemd" ]] && systemctl daemon-reload 2>/dev/null || true
    success "${APP_NAME} 已卸载完成（原有 config.dae 与备份已保留）。"
}

show_help() {
    cat <<EOF
daeX OS 交互式安装与运维部署脚本

用法:
  $0 [命令] [选项]

命令:
  install       交互式安装并配置 daeX（默认命令；已安装时弹出维护菜单）
  update        拉取最新版本并平滑升级（保留现有配置）
  doctor, check 执行环境自检与硬件体检
  uninstall     卸载 daeX 服务及二进制 (可接 --purge)
  start|stop|restart|status|logs  快捷服务管理
  help, -h      显示此帮助信息

选项:
  --port <PORT>            监听端口 (默认: 9091，专机推荐 80)
  --host <HOST>            监听地址 (默认: 0.0.0.0)
  --config <PATH>          指定 dae 配置文件路径 (默认自动探测)
  --bin <PATH>             指定 dae 可执行文件路径 (默认: /usr/local/bin/dae)
  --service <NAME>         指定底层 dae 服务名称 (默认: dae)
  --role <gateway|router|lite>  指定部署形态
  --low-mem <auto|on|off>  内存预算模式 (默认: auto)
  --geodata <full|lite>    GeoData 规则库规格 (full ~28MB / lite ~1.5MB)
  --install-dae            若未安装 dae 核心，自动下载安装
  --install-mosdns         安装并配置 MosDNS v5 服务（支持 systemd / procd）
  --mosdns-port <PORT>     指定 MosDNS 监听端口 (默认: 5335)
  --mosdns-mode <MODE>     MosDNS 与 dae 联动模式 (dae_upstream|dae_frontend|standalone)
  --version <VERSION>      指定安装 Release 版本 (默认: latest)
  --dry-run                仅探测环境并预览安装计划，不改动系统
  --purge                  卸载时同时清理配置与备份
  --no-start               安装后不立即启动服务
  -y, --yes                非交互模式（自动使用智能探测默认值）

示例:
  curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash
  sudo $0 install --role router --port 80 --geodata lite -y
  sudo $0 --dry-run -y
EOF
}

# ------------------------------------------------------------------------------
# 参数解析
# ------------------------------------------------------------------------------
COMMAND=""
NON_INTERACTIVE="false"
NO_START="false"
DRY_RUN="false"
PURGE_FLAG=""
DEPLOY_ROLE=""
SELECTED_LOW_MEM=""
SELECTED_GEODATA=""
INSTALL_DAE_FLAG="false"
INSTALL_MOSDNS_FLAG="false"
CUSTOM_MOSDNS_PORT=""
CUSTOM_MOSDNS_MODE=""

while [[ $# -gt 0 ]]; do
    case "$1" in
        install|update|uninstall|start|stop|restart|status|logs|doctor|check)
            COMMAND="$1"
            shift
            ;;
        --port)           CUSTOM_PORT="$2"; shift 2 ;;
        --host)           CUSTOM_HOST="$2"; shift 2 ;;
        --config)         CUSTOM_CONFIG="$2"; shift 2 ;;
        --bin)            CUSTOM_DAE_BIN="$2"; shift 2 ;;
        --service)        CUSTOM_DAE_SERVICE="$2"; shift 2 ;;
        --role)           DEPLOY_ROLE="$2"; shift 2 ;;
        --low-mem)        SELECTED_LOW_MEM="$2"; shift 2 ;;
        --geodata)        SELECTED_GEODATA="$2"; shift 2 ;;
        --install-dae)    INSTALL_DAE_FLAG="true"; shift ;;
        --install-mosdns) INSTALL_MOSDNS_FLAG="true"; shift ;;
        --mosdns-port)    CUSTOM_MOSDNS_PORT="$2"; shift 2 ;;
        --mosdns-mode)    CUSTOM_MOSDNS_MODE="$2"; shift 2 ;;
        --version)     SPECIFIED_VERSION="$2"; shift 2 ;;
        --dry-run)     DRY_RUN="true"; shift ;;
        --purge)       PURGE_FLAG="--purge"; shift ;;
        --no-start)    NO_START="true"; shift ;;
        -y|--yes)      NON_INTERACTIVE="true"; shift ;;
        -h|--help|help) show_help; exit 0 ;;
        *)             warn "未知参数: $1"; shift ;;
    esac
done

EXPLICIT_CMD="${COMMAND}"
if [[ -z "${COMMAND}" ]]; then COMMAND="install"; fi

# ------------------------------------------------------------------------------
# 主路由执行
# ------------------------------------------------------------------------------
case "${COMMAND}" in
    doctor|check)
        run_doctor_cmd
        ;;
    uninstall)
        probe_host_environment
        do_uninstall
        ;;
    start|stop|restart)
        check_root
        probe_host_environment
        service_action "${APP_NAME}" "${COMMAND}"
        success "${APP_NAME} 已执行 ${COMMAND}"
        ;;
    status)
        probe_host_environment
        service_status "${APP_NAME}"
        ;;
    logs)
        probe_host_environment
        service_logs "${APP_NAME}"
        ;;
    install|update)
        check_root
        probe_host_environment
        print_probe_card

        # 无显式子命令且已安装时，弹出交互式维护菜单
        if [[ -z "${EXPLICIT_CMD}" && "${DAEX_INSTALLED}" == "true" && "${DRY_RUN}" != "true" ]] && is_interactive; then
            run_installed_menu
        fi

        if [[ "${COMMAND}" == "update" ]]; then
            NON_INTERACTIVE="true"
            apply_smart_defaults
        else
            run_interactive_wizard
        fi

        if [[ "${DRY_RUN}" == "true" ]]; then
            info "[DRY-RUN] 演练模式：将按以下参数安装（未对系统执行写入）"
            echo "  role=${DEPLOY_ROLE} init=${INIT_SYSTEM} listen=${SELECTED_HOST}:${SELECTED_PORT} low_mem=${SELECTED_LOW_MEM} geodata=${SELECTED_GEODATA} config=${SELECTED_CONFIG} lan=${SELECTED_LAN_NIC} install_mosdns=${WANT_INSTALL_MOSDNS} mosdns_mode=${SELECTED_MOSDNS_MODE} mosdns_port=${SELECTED_MOSDNS_PORT}"
            exit 0
        fi

        if [[ "${WANT_INSTALL_DAE}" == "true" && "${DAE_INSTALLED}" != "true" ]]; then
            install_dae_core
        fi
        if [[ "${WANT_INSTALL_MOSDNS}" == "true" ]]; then
            install_mosdns_service
        fi
        if [[ "${WANT_FETCH_GEODATA}" == "true" ]]; then
            download_geodata_profile "${SELECTED_GEODATA}"
        fi

        install_binary
        configure_service

        if [[ "${NO_START}" != "true" ]]; then
            start_and_verify_service
            show_welcome_banner
        else
            success "安装完成（--no-start：未立即启动服务）"
        fi
        ;;
    *)
        show_help
        ;;
esac
