#!/usr/bin/env bash
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Run as root: sudo $0" >&2
  exit 1
fi
if [[ ${1:-} != --confirm ]]; then
  read -r -p 'Remove MoServerPanel service and executable, retaining data and security rules? [y/N] ' answer
  [[ "$answer" == y || "$answer" == Y ]] || exit 1
fi
if [[ -x /usr/local/bin/mo-server-panel ]]; then
  /usr/local/bin/mo-server-panel service uninstall
fi
rm -f /usr/local/bin/mo-server-panel
rm -f /usr/local/bin/mo-server-panel.old
systemctl daemon-reload
echo "MoServerPanel removed. User data, firewall rules and fail2ban configuration were retained."
