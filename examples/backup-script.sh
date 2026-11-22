#!/bin/bash

set -euo pipefail

BACKUP_RETENTION=14
PATH_BACKUP='/var/backups/openwrt-controller'
PATH_DATA='/var/local/openwrt-controller'
PATH_WWW_REPO='/var/www/openwrt_controller_repo/'
PATH_CONFIG='/etc/openwrt-controller'

echo "STOPPING controller-service before backup.."
docker stop owrt-controller >/dev/null

mkdir -p "$PATH_BACKUP"
chmod 700 "$PATH_BACKUP"

echo "CREATING BACKUP.."
FILE_BACKUP="${PATH_BACKUP}/backup_$(date "+%Y-%M-%d_%H-%m").tar.xz"
tar -cJf "$FILE_BACKUP" "$PATH_DATA" "$PATH_CONFIG" "$PATH_WWW_REPO"
chmod 600 "$FILE_BACKUP"

echo "BACKUP CREATED: ${FILE_BACKUP}"

echo "STARTING controller-service before backup.."
docker start owrt-controller >/dev/null

echo "APPLYING BACKUP-RETENTION"

files_to_clean="$(ls -tr "$PATH_BACKUP" | head -n -"$BACKUP_RETENTION")"
nr_files_to_clean="$(echo "$files_to_clean" | wc -l)"

if [[ "$nr_files_to_clean" != "0" ]]
then
  for file in $files_to_clean
  do
    full_file="${PATH_BACKUP}/${file}"
    echo " > Cleaning: ${full_file}"
	rm "${full_file}"
  done
fi

echo "FINISHED!"
