#!/usr/bin/env bash
set -euo pipefail

die() { printf '接入失败：%s\n' "$*" >&2; exit 1; }

main() {
  (( EUID == 0 )) || die '请使用 sudo 或 root 运行'
  local hub='' token='' name='' proxy='' data_dir='' managed=false reinstall=false
  while (( $# )); do
    case "$1" in
      --hub|--token|--name|--gh-proxy|--data-dir)
        [[ -n "${2:-}" ]] || die "$1 缺少参数"
        case "$1" in
          --hub) hub=$2 ;;
          --token) token=$2 ;;
          --name) name=$2 ;;
          --gh-proxy) proxy="${2%/}/" ;;
          --data-dir) data_dir=$2 ;;
        esac
        shift 2 ;;
      --managed-only) managed=true; shift ;;
      --reinstall) reinstall=true; shift ;;
      *) die '未知参数' ;;
    esac
  done
  [[ -n "$hub" && -n "$token" ]] || die '请提供 --hub 和 --token'
  local arch
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) die '仅支持 Linux AMD64 或 ARM64' ;;
  esac

  local bin=/usr/local/bin/mo-server-panel unit=/etc/systemd/system/mo-server-panel.service
  local marker=/etc/mo-server-panel/data-dir
  data_dir=${data_dir:-${MSP_DATA_DIR:-}}
  if [[ -z "$data_dir" && -f "$marker" ]]; then read -r data_dir < "$marker"; fi
  data_dir=${data_dir:-/var/lib/mo-server-panel}
  [[ "$data_dir" == /* && "$data_dir" != / && ! -L "$data_dir" && "$data_dir" != *$'\n'* ]] || die '数据目录无效'
  if [[ "$reinstall" == true || ! -x "$bin" || "$("$bin" --help)" != *'fleet join '* ]]; then
    local asset="mo-server-panel-linux-$arch"
    local base="${proxy}https://github.com/mohen-ink/MoServerPanel/releases/latest/download"
    install -d -m 0755 /usr/local/bin
    tmp=$(mktemp -d /usr/local/bin/.mo-fleet.XXXXXX)
    trap 'rm -rf -- "$tmp"' EXIT
    local -a download=(curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 2 --connect-timeout 15 --max-time 300)
    "${download[@]}" -o "$tmp/$asset" "$base/$asset"
    "${download[@]}" -o "$tmp/SHA256SUMS.txt" "$base/SHA256SUMS.txt"
    local sum
    sum=$(awk -v file="$asset" '{sub(/\r$/, "")} $2 == file || $2 == "*" file {print $1}' "$tmp/SHA256SUMS.txt")
    [[ "$sum" =~ ^[a-fA-F0-9]{64}$ ]] || die '缺少 SHA-256 校验值'
    printf '%s  %s\n' "$sum" "$tmp/$asset" | sha256sum -c --status - || die 'SHA-256 校验失败'
    chmod 0755 "$tmp/$asset"
    [[ "$("$tmp/$asset" --help)" == *'fleet join '* ]] || die '最新发布版尚不支持 Fleet'
    mv -fT -- "$tmp/$asset" "$bin"
  fi

  local -a args=(--hub "$hub" --token "$token" --data-dir "$data_dir")
  if [[ -n "$name" ]]; then args+=(--name "$name"); fi
  if [[ "$managed" == true ]]; then args+=(--managed-only); fi
  "$bin" fleet join "${args[@]}"

  # Recreate the systemd unit when its executable or data directory has changed.
  if [[ -f "$unit" ]] && sed -E 's/ --port [0-9]+ --data-dir / --data-dir /' "$unit" | grep -Fx "ExecStart=\"$bin\" --data-dir \"$data_dir\"" >/dev/null; then
    "$bin" service restart
  else
    "$bin" service install --data-dir "$data_dir"
  fi
  sleep 3
  systemctl is-active --quiet mo-server-panel.service || die '请检查 journalctl -u mo-server-panel.service'
  install -d -m 0755 /etc/mo-server-panel
  printf '%s\n' "$data_dir" > "$marker"
  echo '已接入主控，MoServerPanel 服务正在运行。'
}

main "$@"
