#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *) echo 'Unsupported architecture' >&2; exit 1 ;;
esac
asset="mo-server-panel-linux-$arch"
source_binary="${1:-$script_dir/$asset}"
if [[ $# -eq 0 && ! -f "$source_binary" ]]; then source_binary="$script_dir/../release/$asset"; fi
install_path="/usr/local/bin/mo-server-panel"

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Run as root: sudo $0 [binary]" >&2
  exit 1
fi
if [[ ! -f "$source_binary" ]]; then
  echo "Binary not found: $source_binary" >&2
  exit 1
fi

checksums="$(dirname -- "$source_binary")/SHA256SUMS.txt"
expected="$(awk -v asset="$asset" '{sub(/\r$/, ""); if ($2 == asset) print $1}' "$checksums")"
[[ "$expected" =~ ^[0-9a-fA-F]{64}$ ]] || { echo 'Missing SHA256 checksum' >&2; exit 1; }
install -d -m 0755 /usr/local/bin /etc/mo-server-panel
if ! id mo-server-panel >/dev/null 2>&1; then
  useradd --system --user-group --home-dir /var/lib/mo-server-panel --shell /usr/sbin/nologin mo-server-panel
fi
data_dir="${MSP_DATA_DIR:-/var/lib/mo-server-panel}"
if [[ -z "${MSP_DATA_DIR:-}" && -f /etc/mo-server-panel/data-dir ]]; then read -r data_dir < /etc/mo-server-panel/data-dir; fi
[[ "$data_dir" == /* && "$data_dir" != / && ! -L "$data_dir" && "$data_dir" != *$'\n'* ]] || exit 1
if [[ ! -d "$data_dir" ]]; then install -d -m 0700 -o mo-server-panel -g mo-server-panel "$data_dir"; fi
runuser -u mo-server-panel -- test -w "$data_dir" || { echo 'Data directory must be writable by mo-server-panel' >&2; exit 1; }
temp="$(mktemp /usr/local/bin/.mo-server-panel.XXXXXX)"
trap 'rm -f -- "$temp"' EXIT
install -o root -g root -m 0755 "$source_binary" "$temp"
printf '%s  %s\n' "$expected" "$temp" | sha256sum -c -
"$temp" version
if [[ -f "$install_path" ]]; then cp -p --remove-destination "$install_path" "$install_path.old"; fi
mv -fT -- "$temp" "$install_path"
if ! "$install_path" service install --data-dir "$data_dir" || ! sleep 3 || ! systemctl is-active --quiet mo-server-panel.service; then
  if [[ -f "$install_path.old" ]]; then
    mv -fT -- "$install_path.old" "$install_path"
    "$install_path" service install --data-dir "$data_dir"
  fi
  exit 1
fi
printf '%s\n' "$data_dir" > /etc/mo-server-panel/data-dir
echo "Installed MoServerPanel. Default listener: 127.0.0.1:8900"
echo "Data retained on uninstall: $data_dir. First setup: read $data_dir/store/setup-code locally."
