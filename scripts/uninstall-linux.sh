#!/usr/bin/env bash
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Run as root: sudo $0" >&2
  exit 1
fi
if [[ -x /usr/local/bin/mo-server-panel ]]; then
  /usr/local/bin/mo-server-panel service uninstall
fi
rm -f /usr/local/bin/mo-server-panel
rm -f /etc/systemd/system/mo-server-panel.service
systemctl daemon-reload
echo "MoServerPanel removed. User data in /var/lib/mo-server-panel was retained."
