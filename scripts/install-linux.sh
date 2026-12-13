#!/usr/bin/env bash
set -euo pipefail

script_file=${BASH_SOURCE[0]:-}

die() { printf '安装失败：%s\n' "$*" >&2; exit 1; }

choose_settings() {
  port=${MSP_PORT:-8900}
  addr=${MSP_ADDR:-127.0.0.1}
  if [[ -f "$data_dir/store/config.json" ]]; then
    addr=127.0.0.1
    port=8900
    return
  fi

  if [[ ${MSP_NONINTERACTIVE:-0} != 1 ]] && { exec 3<>/dev/tty; } 2>/dev/null; then
    local answer
    if [[ -z ${MSP_PORT:-} ]]; then
      read -r -u 3 -p '面板端口 [8900]：' answer || die '已取消'
      port=${answer:-8900}
    fi
    if [[ -z ${MSP_ADDR:-} ]]; then
      read -r -u 3 -p '监听地址 [1] 仅本机  [2] 所有网卡：' answer || die '已取消'
      case "$answer" in
        ''|1) addr=127.0.0.1 ;;
        2) addr=0.0.0.0 ;;
        *) die '监听方式请选择 1 或 2' ;;
      esac
    fi
    local LC_ALL=C
    while true; do
      IFS= read -rs -u 3 -p '管理员密码（回车随机生成）：' password || die '已取消'
      printf '\n' >&3
      if [[ -z "$password" ]] || (( ${#password} >= 8 && ${#password} <= 72 )); then break; fi
      printf '密码长度为 8 到 72 字节\n' >&3
    done
    exec 3>&-
  fi
  [[ "$port" =~ ^[1-9][0-9]{0,4}$ ]] && (( port <= 65535 )) || die '端口必须为 1 到 65535 的整数'
  [[ "$addr" == 127.0.0.1 || "$addr" == 0.0.0.0 ]] || die 'MSP_ADDR 仅支持 127.0.0.1 或 0.0.0.0'
  if command -v ss >/dev/null && [[ -n "$(ss -H -ltn "sport = :$port")" ]]; then
    die "TCP 端口 $port 已被占用"
  fi
}

show_access() {
  local host=$addr
  printf '\n%s 安装完成\n' "$version"
  if [[ "$addr" == 0.0.0.0 ]]; then
    host=$(hostname -I 2>/dev/null | awk '{for(i=1;i<=NF;i++) if ($i ~ /^[0-9.]+$/) {print $i; exit}}') || host=''
    printf '监听地址：0.0.0.0:%s\n' "$port"
  fi
  printf '面板地址：http://%s:%s/\n' "${host:-服务器IP}" "$port"
  if [[ -n "$password" ]]; then
    printf '账号：admin\n密码：%s\n' "$password"
  else
    printf '账号和密码未变\n'
  fi
}

main() {
  [[ "$(id -u)" == 0 ]] || die '请以 root 登录或使用 sudo bash install-linux.sh'
  (( $# <= 1 )) || die '用法：bash install-linux.sh [本地程序路径]'
  local arch asset script_dir source_binary=${1:-} run_uid run_gid
  local install_path=/usr/local/bin/mo-server-panel
  local run_user=${SUDO_USER:-$(id -un)} data_dir=${MSP_DATA_DIR:-} addr port version result password=''
  run_uid=$(id -u -- "$run_user") || die "账号不存在：$run_user"
  run_gid=$(id -g -- "$run_user")
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die '仅支持 Linux AMD64 或 ARM64' ;;
  esac
  asset="mo-server-panel-linux-$arch"
  if [[ $# == 0 && -n "$script_file" ]]; then
    script_dir="$(cd -- "$(dirname -- "$script_file")" && pwd)"
    if [[ -f "$script_dir/$asset" ]]; then
      source_binary="$script_dir/$asset"
    elif [[ -f "$script_dir/../release/$asset" ]]; then
      source_binary="$script_dir/../release/$asset"
    fi
  fi
  if [[ $# == 1 && ! -f "$source_binary" ]]; then die "找不到本地程序：$source_binary"; fi
  if [[ -z "$data_dir" && -f /etc/mo-server-panel/data-dir ]]; then
    read -r data_dir < /etc/mo-server-panel/data-dir
  fi
  data_dir=${data_dir:-/var/lib/mo-server-panel}
  [[ "$data_dir" == /* && "$data_dir" != / && ! -L "$data_dir" && "$data_dir" != *$'\n'* ]] || die '数据目录无效'
  printf 'MoServerPanel · Linux %s · 运行账号 %s\n' "$arch" "$run_user"
  choose_settings

  install -d -m 0755 /usr/local/bin /etc/mo-server-panel
  temp=$(mktemp /usr/local/bin/.mo-server-panel.XXXXXX)
  trap 'rm -f -- "$temp"' EXIT
  if [[ -n "$source_binary" ]]; then
    echo "使用本地程序：$source_binary"
    install -o root -g root -m 0755 "$source_binary" "$temp"
  else
    command -v curl >/dev/null || die '在线安装需要 curl'
    echo "正在从 GitHub 下载最新正式版 $asset …"
    curl -q -fSL --proto '=https' --proto-redir '=https' --retry 2 --connect-timeout 15 --max-time 300 \
      -o "$temp" "https://github.com/mohen-ink/MoServerPanel/releases/latest/download/$asset"
    chmod 0755 "$temp"
  fi
  version=$("$temp" version) || die '无法运行所选程序'
  [[ "$version" == 'MoServerPanel v'* ]] || die '无法识别程序版本'
  [[ "$("$temp" --help)" == *'--password-stdin'* ]] || die "$version 不支持安装时设置密码"
  if [[ ! -d "$data_dir" ]]; then
    install -d -m 0700 -o "$run_uid" -g "$run_gid" "$data_dir"
  fi
  local -a as_user=()
  if [[ "$run_uid" != 0 ]]; then as_user=(runuser -u "$run_user" --); fi
  "${as_user[@]}" test -w "$data_dir" || die "账号 $run_user 无法写入 $data_dir，请检查目录权限"
  result=$("${as_user[@]}" "$temp" init-listener --data-dir "$data_dir" --addr "$addr" --port "$port" --password-stdin <<< "$password") || die '初始化面板失败'
  read -r addr port <<< "$result"
  password=''
  if [[ "$result" == *$'\n'* ]]; then password=${result#*$'\n'}; fi

  local backup=false
  if [[ -f "$install_path" ]]; then
    cp -p --remove-destination "$install_path" "$install_path.old"
    backup=true
  fi
  mv -fT -- "$temp" "$install_path"
  if ! "$install_path" service install --data-dir "$data_dir" || ! sleep 3 || ! systemctl is-active --quiet mo-server-panel.service; then
    if [[ -n "$password" ]]; then printf '账号：admin\n密码：%s\n' "$password"; fi
    if [[ "$backup" == true ]]; then
      echo '服务启动失败，正在恢复上一个版本。' >&2
      mv -fT -- "$install_path.old" "$install_path"
      "$install_path" service install --data-dir "$data_dir"
    fi
    die '请检查 journalctl -u mo-server-panel.service'
  fi
  printf '%s\n' "$data_dir" > /etc/mo-server-panel/data-dir
  show_access
}

main "$@"
