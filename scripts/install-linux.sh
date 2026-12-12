#!/usr/bin/env bash
set -euo pipefail

# In a function Bash can report "main" even for a script piped to stdin.
script_file=${BASH_SOURCE[0]:-}

die() { printf '安装失败：%s\n' "$*" >&2; exit 1; }

choose_listener() {
  port=${MSP_PORT:-8900}
  addr=${MSP_ADDR:-127.0.0.1}
  if [[ -f "$data_dir/store/config.json" ]]; then
    echo '检测到已有配置，保留原监听地址和端口。'
    addr=127.0.0.1
    port=8900
    return
  fi

  # With curl | bash, standard input contains the script itself.
  if [[ ${MSP_NONINTERACTIVE:-0} != 1 ]] && { exec 3<>/dev/tty; } 2>/dev/null; then
    local answer
    if [[ -z ${MSP_PORT:-} ]]; then
      read -r -u 3 -p '面板端口 [8900]：' answer || die '已取消'
      port=${answer:-8900}
    fi
    if [[ -z ${MSP_ADDR:-} ]]; then
      read -r -u 3 -p '监听方式 [1] 仅本机  [2] 所有网卡（可能暴露到公网，HTTP 未加密）：' answer || die '已取消'
      case "$answer" in
        ''|1) addr=127.0.0.1 ;;
        2) addr=0.0.0.0 ;;
        *) die '监听方式请选择 1 或 2' ;;
      esac
    fi
    exec 3>&-
  fi
  [[ "$port" =~ ^[1-9][0-9]{0,4}$ ]] && (( port <= 65535 )) || die '端口必须为 1 到 65535 的整数'
  [[ "$addr" == 127.0.0.1 || "$addr" == 0.0.0.0 ]] || die 'MSP_ADDR 仅支持 127.0.0.1 或 0.0.0.0'
  if command -v ss >/dev/null && [[ -n "$(ss -H -ltn "sport = :$port")" ]]; then
    die "TCP 端口 $port 已被占用"
  fi
}

show_access() {
  printf '\n%s 安装成功，服务已启动并设置开机自启。\n' "$version"
  printf '运行账号：%s\n数据目录：%s\n监听地址：%s:%s\n' "$run_user" "$data_dir" "$addr" "$port"
  if [[ "$addr" == 0.0.0.0 ]]; then
    echo "初始化后可通过 http://<服务器IP>:$port 访问。未修改防火墙，公网访问请配置 HTTPS。"
  fi
  if [[ "$addr" == 127.0.0.1 || "$addr" == 0.0.0.0 ]]; then
    echo "可在本地电脑执行：ssh -N -L $port:127.0.0.1:$port $run_user@<服务器地址>"
    echo "保持 SSH 连接，在浏览器打开 http://127.0.0.1:$port/"
  fi
  if [[ -f "$data_dir/store/setup-code" ]]; then
    printf '首次初始化仅允许本机或 SSH 隧道访问。在服务器查看一次性确认码：cat %q\n' "$data_dir/store/setup-code"
  fi
  local prefix=''
  if [[ "$run_uid" != 0 ]]; then prefix='sudo '; fi
  echo "查看状态：${prefix}mo-server-panel service status"
  echo "服务管理：${prefix}mo-server-panel service restart（也可使用 stop 或 start）"
  echo "查看日志：${prefix}journalctl -u mo-server-panel.service -n 100 --no-pager"
}

main() {
  [[ "$(id -u)" == 0 ]] || die '请以 root 登录或使用 sudo bash install-linux.sh'
  (( $# <= 1 )) || die '用法：bash install-linux.sh [本地程序路径]'
  local arch asset script_dir source_binary=${1:-} run_uid run_gid
  local install_path=/usr/local/bin/mo-server-panel
  local run_user=${SUDO_USER:-$(id -un)} data_dir=${MSP_DATA_DIR:-} addr port version listener
  run_uid=$(id -u -- "$run_user") || die "账号不存在：$run_user"
  run_gid=$(id -g -- "$run_user")
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die '仅支持 Linux AMD64 或 ARM64' ;;
  esac
  asset="mo-server-panel-linux-$arch"
  # Only a script run from a file may auto-select a local binary.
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
  choose_listener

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
  [[ "$("$temp" --help)" == *' init-listener '* ]] || die "$version 不支持当前安装方式，请使用配套版本"
  echo "$version"
  if [[ ! -d "$data_dir" ]]; then
    install -d -m 0700 -o "$run_uid" -g "$run_gid" "$data_dir"
  fi
  local -a as_user=()
  if [[ "$run_uid" != 0 ]]; then as_user=(runuser -u "$run_user" --); fi
  "${as_user[@]}" test -w "$data_dir" || die "账号 $run_user 无法写入 $data_dir，请检查目录权限"
  listener=$("${as_user[@]}" "$temp" init-listener --data-dir "$data_dir" --addr "$addr" --port "$port") || die '读取或初始化面板配置失败'
  read -r addr port <<< "$listener"

  local backup=false
  if [[ -f "$install_path" ]]; then
    cp -p --remove-destination "$install_path" "$install_path.old"
    backup=true
  fi
  mv -fT -- "$temp" "$install_path"
  if ! "$install_path" service install --data-dir "$data_dir" || ! sleep 3 || ! systemctl is-active --quiet mo-server-panel.service; then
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
