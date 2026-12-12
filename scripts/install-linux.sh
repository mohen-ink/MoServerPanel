#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source_binary="${1:-$script_dir/../mo-server-panel-linux-amd64}"
install_path="/usr/local/bin/mo-server-panel"

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Run as root: sudo $0 [binary]" >&2
  exit 1
fi
if [[ ! -f "$source_binary" ]]; then
  echo "Binary not found: $source_binary" >&2
  exit 1
fi

install -d -m 0755 /etc/mo-server-panel /var/lib/mo-server-panel /var/log/mo-server-panel
if ! id mo-server-panel >/dev/null 2>&1; then
  useradd --system --home-dir /var/lib/mo-server-panel --shell /usr/sbin/nologin mo-server-panel
fi
install -m 0755 "$source_binary" "$install_path"
chown root:root "$install_path"
chown -R mo-server-panel:mo-server-panel /var/lib/mo-server-panel /var/log/mo-server-panel
"$install_path" service install --data-dir /var/lib/mo-server-panel
echo "Installed MoServerPanel. Default listener: 127.0.0.1:8900"
echo "User data is stored in /var/lib/mo-server-panel and is retained on uninstall."
