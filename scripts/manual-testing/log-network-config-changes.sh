#/bin/sh

rm -f /tmp/network.log
for i in $(seq 1 20)
do
  { echo "####### $(date) ########"; cat /etc/config/network; } >> /tmp/network.log
  sleep 1
done &
