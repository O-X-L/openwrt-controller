#!/bin/bash

if [ -z "$1" ]
then
  echo "Error: Supply test-server IP as sys-arg #1"
  exit 1
fi

TARGET_SERVER="$1"

set -euo pipefail

cd "$(dirname "$0")/../.."

PATH_REPO="$(pwd)"
DST_PATH="/var/lib/openwrt-controller"

ssh "$TARGET_SERVER" -C "rsync --version >/dev/null 2>/dev/null && echo 'OK: rsync found on remote server' || echo 'ERROR: No rsync found on remote server'"
ssh "$TARGET_SERVER" -C "sudo rsync --version >/dev/null 2>/dev/null && echo 'OK: user has rsync sudo-privileges' || echo 'ERROR: user needs sudo-privileges for rync'"

# TO ADD REMOTE RSYNC SUDO-PRIVILEGES:
# echo "$USER ALL=(ALL) NOPASSWD: /usr/bin/rsync" > ~/openwrt_controller
# sudo mv ~/openwrt_controller /etc/sudoers.d/openwrt_controller
# sudo chown root:root /etc/sudoers.d/openwrt_controller
# sudo visudo -cf /etc/sudoers.d/openwrt_controller
# sudo chmod 440 /etc/sudoers.d/openwrt_controller

echo "INFO: Syncing server-side code.."
rsync -az --delete \
  --rsync-path="sudo rsync" \
  --exclude='backend/.gocache/' \
  --exclude='frontend/.npm-home/' \
  --exclude='frontend/node_modules/' \
  "${PATH_REPO}/server/" \
  "${TARGET_SERVER}:${DST_PATH}/server/"

echo "INFO: Syncing client-side code.."
rsync -az --delete \
  --rsync-path="sudo rsync" \
  "${PATH_REPO}/client/" \
  "${TARGET_SERVER}:${DST_PATH}/client/"

echo "INFO: Syncing scripts.."
rsync -az --delete \
  --rsync-path="sudo rsync" \
  "${PATH_REPO}/scripts/" \
  "${TARGET_SERVER}:${DST_PATH}/scripts/"

echo "INFO: Updating Dockerfile.."
rsync -az --delete \
  --rsync-path="sudo rsync" \
  "${PATH_REPO}/Dockerfile" \
  "${TARGET_SERVER}:${DST_PATH}/"

echo "Commands to run:"
echo " > cd ${DST_PATH} && docker build --network=host -t owrt-controller ."
echo " > docker stop owrt-controller && docker rm owrt-controller"
echo " > docker run -d --name owrt-controller --restart always -v /var/local/openwrt-controller/:/data:rw --env-file=/etc/openwrt-controller/config --network=host owrt-controller"
