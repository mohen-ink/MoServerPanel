#!/usr/bin/env bash
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true ]] || { echo 'Only run on disposable CI runners.' >&2; exit 1; }
cd release
sha256sum -c SHA256SUMS.txt
chmod +x mo-server-panel-linux-amd64
./mo-server-panel-linux-amd64 version
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted && ! -e /usr/local/bin/mo-server-panel ]]
sudo MSP_NONINTERACTIVE=1 bash install-linux.sh > /dev/null
sudo systemctl is-enabled mo-server-panel.service
sudo systemctl is-active mo-server-panel.service
test "$(systemctl show -p User --value mo-server-panel.service)" = root
curl -fsS --retry 10 --retry-connrefused http://127.0.0.1:8900/api/system/capabilities | jq -e '.os == "linux" and .features.selfUpdate and .features.webTerminal and (.features.rdp | not)'
curl -fsS http://127.0.0.1:8900/api/auth/status | jq -e '.initialized'
sudo touch /var/lib/mo-server-panel/retained
sudo MSP_NONINTERACTIVE=1 bash install-linux.sh > /dev/null
sudo mo-server-panel service restart
sudo mo-server-panel service status
sudo bash uninstall-linux.sh --confirm
sudo test -f /var/lib/mo-server-panel/retained
test ! -e /usr/local/bin/mo-server-panel
