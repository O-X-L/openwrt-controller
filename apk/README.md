# OpenWRT Controller - APK Repository/Mirror

This directory contains the pre-built "`controller-agent`" APK-packages that can be installed on OpenWRT devices.

For more infos see: [Documentation - Onboarding Devices](https://openwrt-controller.oxl.app/usage/5_device-onboarding.html)

## Scripts

The scripts contained in this directory are built from "[client/setup.sh](https://github.com/O-X-L/openwrt-controller/blob/latest/client/setup.sh)".

* Use "`setup.sh`" to install the "`controller-agent`" from a APK repository
* Use "`setup.sh local`" (or pass the path to a ".apk" file) to install the "`controller-agent`" from a local ".apk" you already downloaded and placed under `/tmp/controller-agent*.apk`

Both require you to pipe the "Onboarding Config-Blob" via Stdin like: `cat /tmp/onboarding.txt | sh /tmp/setup.sh` (add `local` for the offline case)

## Build

These packages are built with the script `scripts/dev/build_apk_repo.sh`.

If you want to serve a local APK-repository and build the packages yourself - see: [Usage - Local APK Repository](https://openwrt-controller.oxl.app/usage/local_apk_repo.html)


## Project Sources

See: 

* https://github.com/O-X-L/openwrt-controller
* https://codeberg.org/OXL/openwrt-controller
