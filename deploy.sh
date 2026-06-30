#!/usr/bin/env bash

set -Eeuo pipefail

APP_NAME="SubGo"
DEFAULT_REPO_URL="https://github.com/tionmon/subgo.git"
INSTALL_DIR="${SUBGO_INSTALL_DIR:-/opt/subgo}"
REPO_URL="${SUBGO_REPO_URL:-$DEFAULT_REPO_URL}"

if [[ -t 1 ]]; then
  RED='\033[0;31m'
  GREEN='\033[0;32m'
  YELLOW='\033[0;33m'
  BLUE='\033[0;34m'
  BOLD='\033[1m'
  RESET='\033[0m'
else
  RED=''
  GREEN=''
  YELLOW=''
  BLUE=''
  BOLD=''
  RESET=''
fi

info() { printf "%b[信息]%b %s\n" "$BLUE" "$RESET" "$*"; }
success() { printf "%b[完成]%b %s\n" "$GREEN" "$RESET" "$*"; }
warn() { printf "%b[注意]%b %s\n" "$YELLOW" "$RESET" "$*"; }
fatal() { printf "%b[错误]%b %s\n" "$RED" "$RESET" "$*" >&2; exit 1; }

has_tty() { [[ -r /dev/tty && -w /dev/tty ]]; }

prompt() {
  local message="$1" default_value="${2:-}" answer
  if ! has_tty || [[ "${SUBGO_NONINTERACTIVE:-0}" == "1" ]]; then
    printf '%s' "$default_value"
    return
  fi
  if [[ -n "$default_value" ]]; then
    printf "%b%s%b [%s]: " "$BOLD" "$message" "$RESET" "$default_value" > /dev/tty
  else
    printf "%b%s%b: " "$BOLD" "$message" "$RESET" > /dev/tty
  fi
  IFS= read -r answer < /dev/tty || true
  printf '%s' "${answer:-$default_value}"
}

confirm() {
  local message="$1" default_answer="${2:-y}" hint answer
  if ! has_tty || [[ "${SUBGO_NONINTERACTIVE:-0}" == "1" ]]; then
    [[ "$default_answer" == "y" ]]
    return
  fi
  if [[ "$default_answer" == "y" ]]; then hint="Y/n"; else hint="y/N"; fi
  printf "%b%s%b [%s]: " "$BOLD" "$message" "$RESET" "$hint" > /dev/tty
  IFS= read -r answer < /dev/tty || true
  answer="${answer:-$default_answer}"
  [[ "$answer" =~ ^[Yy]$ ]]
}

run_root() {
  if [[ "$EUID" -eq 0 ]]; then
    "$@"
  elif command -v sudo >/dev/null 2>&1; then
    sudo "$@"
  else
    fatal "需要管理员权限，请安装 sudo 或使用 root 用户运行。"
  fi
}

install_packages() {
  local need_docker="$1"
  [[ -r /etc/os-release ]] || fatal "无法识别 Linux 发行版，请先手动安装 Docker、Compose、Git 和 curl。"
  # shellcheck disable=SC1091
  . /etc/os-release
  info "正在安装部署依赖……"
  case "${ID:-}" in
    ubuntu|debian|linuxmint)
      run_root apt-get update
      if [[ "$need_docker" == "1" ]]; then
        if ! run_root env DEBIAN_FRONTEND=noninteractive apt-get install -y docker.io docker-compose-v2 git curl ca-certificates; then
          run_root env DEBIAN_FRONTEND=noninteractive apt-get install -y docker.io docker-compose git curl ca-certificates
        fi
      else
        run_root env DEBIAN_FRONTEND=noninteractive apt-get install -y git curl ca-certificates
      fi
      ;;
    fedora|rhel|centos|rocky|almalinux)
      if [[ "$need_docker" == "1" ]]; then
        run_root dnf install -y docker docker-compose-plugin git curl ca-certificates || \
          run_root yum install -y docker docker-compose-plugin git curl ca-certificates
      else
        run_root dnf install -y git curl ca-certificates || run_root yum install -y git curl ca-certificates
      fi
      ;;
    alpine)
      if [[ "$need_docker" == "1" ]]; then
        run_root apk add --no-cache docker docker-cli-compose git curl ca-certificates
      else
        run_root apk add --no-cache git curl ca-certificates
      fi
      ;;
    *)
      fatal "暂不支持自动安装 ${ID:-unknown} 的依赖，请先安装 Docker、Compose、Git 和 curl 后重试。"
      ;;
  esac
}

DOCKER_AS_ROOT=0

docker_run() {
  if [[ "$DOCKER_AS_ROOT" == "1" ]]; then
    run_root docker "$@"
  else
    docker "$@"
  fi
}

start_docker() {
  if command -v systemctl >/dev/null 2>&1; then
    run_root systemctl enable --now docker >/dev/null
  elif command -v service >/dev/null 2>&1; then
    run_root service docker start >/dev/null
  fi
}

compose() {
  if docker_run compose version >/dev/null 2>&1; then
    docker_run compose "$@"
  elif command -v docker-compose >/dev/null 2>&1; then
    if [[ "$DOCKER_AS_ROOT" == "1" ]]; then
      run_root docker-compose "$@"
    else
      docker-compose "$@"
    fi
  else
    fatal "未找到 Docker Compose，请安装 Compose v2 后重试。"
  fi
}

ensure_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    confirm "未检测到 Docker，是否自动安装" y || fatal "部署需要 Docker 和 Docker Compose。"
    install_packages 1
  fi
  if docker info >/dev/null 2>&1; then
    DOCKER_AS_ROOT=0
  elif run_root docker info >/dev/null 2>&1; then
    DOCKER_AS_ROOT=1
  else
    start_docker
    if docker info >/dev/null 2>&1; then
      DOCKER_AS_ROOT=0
    elif run_root docker info >/dev/null 2>&1; then
      DOCKER_AS_ROOT=1
    else
      fatal "Docker 服务未正常运行，请检查后重试。"
    fi
  fi
  if ! docker_run compose version >/dev/null 2>&1 && ! command -v docker-compose >/dev/null 2>&1; then
    confirm "未检测到 Docker Compose，是否自动安装" y || fatal "部署需要 Docker Compose。"
    install_packages 1
    if ! docker_run compose version >/dev/null 2>&1 && ! command -v docker-compose >/dev/null 2>&1; then
      fatal "Docker Compose 安装失败，请手动安装 Compose v2 后重试。"
    fi
  fi
}

SCRIPT_DIR=""
if [[ -n "${BASH_SOURCE[0]:-}" ]]; then
  SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" 2>/dev/null && pwd -P || true)"
fi

prepare_project() {
  if [[ -n "$SCRIPT_DIR" && -f "$SCRIPT_DIR/compose.yaml" && -f "$SCRIPT_DIR/Dockerfile" ]]; then
    PROJECT_DIR="$SCRIPT_DIR"
    return
  fi

  if ! command -v git >/dev/null 2>&1 || ! command -v curl >/dev/null 2>&1; then
    install_packages 0
  fi
  if [[ -d "$INSTALL_DIR/.git" ]]; then
    PROJECT_DIR="$INSTALL_DIR"
  elif [[ -e "$INSTALL_DIR" && -n "$(ls -A "$INSTALL_DIR" 2>/dev/null || true)" ]]; then
    fatal "安装目录 $INSTALL_DIR 已存在且不是 SubGo 仓库。可通过 SUBGO_INSTALL_DIR 指定其他目录。"
  else
    run_root mkdir -p "$INSTALL_DIR"
    if [[ "$EUID" -ne 0 ]]; then
      run_root chown "$(id -u):$(id -g)" "$INSTALL_DIR"
    fi
    info "正在下载 $APP_NAME……"
    git clone --depth 1 "$REPO_URL" "$INSTALL_DIR"
    PROJECT_DIR="$INSTALL_DIR"
  fi
}

refresh_project() {
  if [[ -d "$PROJECT_DIR/.git" ]] && git -C "$PROJECT_DIR" remote get-url origin >/dev/null 2>&1; then
    info "正在获取最新版本……"
    git -C "$PROJECT_DIR" pull --ff-only
  fi
}

read_env_value() {
  local key="$1" line
  [[ -f "$ENV_FILE" ]] || return 0
  line="$(grep -m1 "^${key}=" "$ENV_FILE" 2>/dev/null || true)"
  printf '%s' "${line#*=}"
}

generate_secret() {
  od -An -N32 -tx1 /dev/urandom | tr -d ' \n'
}

valid_domain() {
  [[ "$1" =~ ^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$ ]]
}

valid_port() {
  [[ "$1" =~ ^[0-9]+$ ]] && (( 10#$1 >= 1 && 10#$1 <= 65535 ))
}

choose_cleanup_policy() {
  local current="$1" choice default_choice=1
  if ! has_tty || [[ "${SUBGO_NONINTERACTIVE:-0}" == "1" ]]; then
    printf '%s' "${SUBGO_CLEANUP_POLICY:-$current}"
    return
  fi
  case "$current" in
    daily) default_choice=2 ;;
    weekly) default_choice=3 ;;
    on-import) default_choice=4 ;;
  esac
  printf "\n节点自动清理策略：\n  1) 永不自动删除（推荐）\n  2) 保留 24 小时\n  3) 保留 7 天\n  4) 每次批量导入时替换旧节点\n" > /dev/tty
  choice="$(prompt "请选择" "$default_choice")"
  case "$choice" in
    1) printf 'never' ;;
    2) printf 'daily' ;;
    3) printf 'weekly' ;;
    4) printf 'on-import' ;;
    *) fatal "无效的清理策略选项。" ;;
  esac
}

configure() {
  local old_domain old_port old_policy subscription_token api_key domain port policy bind
  old_domain="$(read_env_value DOMAIN)"
  old_port="$(read_env_value APP_PORT)"
  old_policy="$(read_env_value CLEANUP_POLICY)"
  subscription_token="$(read_env_value SUBSCRIPTION_TOKEN)"
  api_key="$(read_env_value API_KEY)"

  domain="${SUBGO_DOMAIN:-$(prompt "绑定域名（已解析到本机时填写，留空则使用 IP）" "$old_domain")}"
  domain="${domain,,}"
  if [[ -n "$domain" ]] && ! valid_domain "$domain"; then
    fatal "域名格式不正确：$domain"
  fi

  if [[ -n "$domain" ]]; then
    port="${old_port:-8080}"
    bind="127.0.0.1"
  else
    port="${SUBGO_PORT:-$(prompt "HTTP 服务端口" "${old_port:-8080}")}"
    valid_port "$port" || fatal "端口必须是 1-65535 之间的整数。"
    bind="0.0.0.0"
  fi

  policy="$(choose_cleanup_policy "${old_policy:-never}")"
  case "$policy" in never|daily|weekly|on-import) ;; *) fatal "无效的清理策略：$policy" ;; esac

  if [[ -z "$subscription_token" || "$subscription_token" == change-this-* ]]; then
    subscription_token="$(generate_secret)"
  fi
  if [[ -z "$api_key" || "$api_key" == change-this-* || "$api_key" == "$subscription_token" ]]; then
    api_key="$(generate_secret)"
  fi

  umask 077
  {
    printf 'SUBSCRIPTION_TOKEN=%s\n' "$subscription_token"
    printf 'API_KEY=%s\n' "$api_key"
    printf 'CLEANUP_POLICY=%s\n' "$policy"
    printf 'CLEANUP_CHECK_INTERVAL=1h\n'
    printf 'LISTEN_ADDR=:8080\n'
    printf 'DATA_FILE=/data/nodes.json\n'
    printf 'APP_BIND=%s\n' "$bind"
    printf 'APP_PORT=%s\n' "$port"
    printf 'DOMAIN=%s\n' "$domain"
  } > "$ENV_FILE.tmp"
  mv "$ENV_FILE.tmp" "$ENV_FILE"
  chmod 600 "$ENV_FILE"
  success "配置已生成，访问凭据无需手工填写。"
}

open_firewall() {
  local domain="$1" port="$2"
  if command -v ufw >/dev/null 2>&1 && run_root ufw status 2>/dev/null | grep -q '^Status: active'; then
    confirm "检测到 UFW，是否自动放行所需端口" y || return 0
    if [[ -n "$domain" ]]; then
      run_root ufw allow 80/tcp
      run_root ufw allow 443/tcp
      run_root ufw allow 443/udp
    else
      run_root ufw allow "${port}/tcp"
    fi
  elif command -v firewall-cmd >/dev/null 2>&1 && run_root firewall-cmd --state >/dev/null 2>&1; then
    confirm "检测到 firewalld，是否自动放行所需端口" y || return 0
    if [[ -n "$domain" ]]; then
      run_root firewall-cmd --permanent --add-service=http
      run_root firewall-cmd --permanent --add-service=https
    else
      run_root firewall-cmd --permanent --add-port="${port}/tcp"
    fi
    run_root firewall-cmd --reload
  fi
}

public_ip() {
  local ip=""
  ip="$(curl -4fsS --max-time 5 https://api.ipify.org 2>/dev/null || true)"
  if [[ -z "$ip" ]]; then
    ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
  fi
  printf '%s' "${ip:-服务器IP}"
}

show_info() {
  local domain port token api_key base_url
  domain="$(read_env_value DOMAIN)"
  port="$(read_env_value APP_PORT)"
  token="$(read_env_value SUBSCRIPTION_TOKEN)"
  api_key="$(read_env_value API_KEY)"
  if [[ -n "$domain" ]]; then
    base_url="https://$domain"
  else
    base_url="http://$(public_ip):${port:-8080}"
  fi

  printf "\n%b%s 部署信息%b\n" "$BOLD" "$APP_NAME" "$RESET"
  printf "  服务地址：%s\n" "$base_url"
  printf "  订阅地址：%s/c/?token=%s\n" "$base_url" "$token"
  printf "  管理密钥：%s\n" "$api_key"
  printf "  配置文件：%s\n" "$ENV_FILE"
  printf "  管理命令：cd %s && bash deploy.sh\n\n" "$PROJECT_DIR"
  warn "订阅地址和管理密钥包含敏感凭据，请勿公开分享。"
}

deploy() {
  local domain port profile_args=() attempt
  if ! command -v curl >/dev/null 2>&1; then
    install_packages 0
  fi
  ensure_docker
  domain="$(read_env_value DOMAIN)"
  port="$(read_env_value APP_PORT)"
  open_firewall "$domain" "${port:-8080}"

  cd "$PROJECT_DIR"
  if [[ -n "$domain" ]]; then
    profile_args=(--profile https)
  else
    compose --profile https stop caddy >/dev/null 2>&1 || true
    compose --profile https rm -f caddy >/dev/null 2>&1 || true
  fi
  info "正在校验配置并启动容器……"
  compose "${profile_args[@]}" config --quiet
  compose "${profile_args[@]}" up -d --build --remove-orphans

  for attempt in {1..30}; do
    if curl -fsS "http://127.0.0.1:${port:-8080}/healthz" >/dev/null 2>&1; then
      success "$APP_NAME 已启动并通过健康检查。"
      show_info
      return
    fi
    sleep 1
  done
  compose "${profile_args[@]}" ps
  fatal "服务未能在 30 秒内通过健康检查，请运行 bash deploy.sh logs 查看日志。"
}

select_action() {
  local choice
  if [[ ! -f "$ENV_FILE" ]]; then
    printf 'install'
    return
  fi
  if [[ -n "${1:-}" ]]; then
    printf '%s' "$1"
    return
  fi
  if ! has_tty || [[ "${SUBGO_NONINTERACTIVE:-0}" == "1" ]]; then
    printf 'update'
    return
  fi
  printf "\n请选择操作：\n  1) 更新 / 重新部署（保留配置和数据）\n  2) 修改部署配置\n  3) 查看部署信息\n  4) 查看实时日志\n  5) 停止服务\n" > /dev/tty
  choice="$(prompt "请选择" "1")"
  case "$choice" in
    1) printf 'update' ;;
    2) printf 'configure' ;;
    3) printf 'info' ;;
    4) printf 'logs' ;;
    5) printf 'stop' ;;
    *) fatal "无效选项。" ;;
  esac
}

main() {
  [[ "$(uname -s)" == "Linux" ]] || fatal "一键部署脚本仅支持 Linux 服务器。"
  printf "\n%b%s 一键部署%b\n\n" "$BOLD" "$APP_NAME" "$RESET"
  prepare_project
  ENV_FILE="$PROJECT_DIR/.env"
  local action
  action="$(select_action "${1:-}")"

  case "$action" in
    install)
      configure
      deploy
      ;;
    update)
      refresh_project
      deploy
      ;;
    configure)
      configure
      deploy
      ;;
    info)
      show_info
      ;;
    logs)
      ensure_docker
      cd "$PROJECT_DIR"
      compose --profile https logs -f --tail=100
      ;;
    stop)
      ensure_docker
      cd "$PROJECT_DIR"
      compose --profile https stop
      success "服务已停止，配置和数据均已保留。"
      ;;
    *)
      fatal "未知操作：$action（支持 install、update、configure、info、logs、stop）"
      ;;
  esac
}

if [[ -z "${BASH_SOURCE[0]:-}" || "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
