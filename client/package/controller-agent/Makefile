include $(TOPDIR)/rules.mk

PKG_NAME:=controller-agent
PKG_VERSION:=1.3.3
PKG_RELEASE:=1

include $(INCLUDE_DIR)/package.mk

define Package/controller-agent
  SECTION:=net
  CATEGORY:=Network
  TITLE:=Central Management Agent for OpenWRT-Devices
  URL:=https://openwrt-controller.oxl.app
  DEPENDS:=+lua-eco +lua-eco-mqtt +lua-eco-ssl +lua-eco-ubus +lua-eco-uci +lua-eco-dns +lua-cjson-lua5.4 +curl
  PKGARCH:=all
endef

define Package/controller-agent/description
  A lightweight mTLS and MQTT management agent for OpenWrt devices.
endef

define Build/Configure
endef

define Build/Compile
endef

define Package/controller-agent/install
	$(INSTALL_DIR) $(1)/usr/sbin
	$(INSTALL_DIR) $(1)/usr/lib/lua/5.4
	$(INSTALL_DIR) $(1)/usr/lib/controller-agent
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_DIR) $(1)/etc/uci-defaults
	$(INSTALL_DIR) $(1)/lib/upgrade/keep.d

	$(INSTALL_BIN) ./files/usr/sbin/controller-agent.lua $(1)/usr/sbin/controller-agent.lua
	$(INSTALL_DATA) ./files/usr/sbin/controller-agent-mqtt.lua $(1)/usr/lib/lua/5.4/controller-agent-mqtt.lua
	$(INSTALL_DATA) ./files/usr/sbin/controller-agent-json.lua $(1)/usr/lib/lua/5.4/controller-agent-json.lua
	$(INSTALL_BIN) ./files/usr/sbin/controller-agent-cleanup.sh $(1)/usr/sbin/controller-agent-cleanup.sh
	$(INSTALL_BIN) ./files/usr/sbin/controller-agent-reinstall.sh $(1)/usr/sbin/controller-agent-reinstall.sh
	$(INSTALL_BIN) ./files/etc/init.d/controller-agent $(1)/etc/init.d/controller-agent
	$(INSTALL_BIN) ./files/etc/init.d/controller-agent-reinstall $(1)/etc/init.d/controller-agent-reinstall
	$(INSTALL_DATA) ./files/etc/config/controller-agent $(1)/etc/config/controller-agent
	$(INSTALL_BIN) ./files/etc/uci-defaults/zz-controller-agent-reinstall $(1)/etc/uci-defaults/zz-controller-agent-reinstall
	$(INSTALL_DATA) ./files/lib/upgrade/keep.d/controller-agent $(1)/lib/upgrade/keep.d/controller-agent

	echo "$(PKG_VERSION)" > $(1)/usr/lib/controller-agent/version

	chmod 600 $(1)/usr/sbin/controller-agent.lua
	chmod 755 $(1)/usr/sbin/controller-agent-cleanup.sh
	chmod 755 $(1)/usr/sbin/controller-agent-reinstall.sh
	chmod 755 $(1)/etc/init.d/controller-agent
	chmod 755 $(1)/etc/init.d/controller-agent-reinstall
	chmod 600 $(1)/etc/config/controller-agent
	chmod 644 $(1)/usr/lib/controller-agent/version
endef

define Package/controller-agent/postinst
#!/bin/sh
grep -qF "controller-agent-cleanup.sh" /etc/crontabs/root 2>/dev/null || \
	echo "0 * * * * /usr/sbin/controller-agent-cleanup.sh" >> /etc/crontabs/root
/etc/init.d/cron enable >/dev/null 2>&1
/etc/init.d/cron start >/dev/null 2>&1 || /etc/init.d/cron restart >/dev/null 2>&1
exit 0
endef

define Package/controller-agent/prerm
#!/bin/sh
sed -i '\|controller-agent-cleanup.sh|d' /etc/crontabs/root 2>/dev/null
exit 0
endef

$(eval $(call BuildPackage,controller-agent))
