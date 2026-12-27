include $(TOPDIR)/rules.mk

PKG_NAME:=controller-agent-bootstrap
PKG_VERSION:=1.0.1
PKG_RELEASE:=1

include $(INCLUDE_DIR)/package.mk

define Package/controller-agent-bootstrap
  SECTION:=net
  CATEGORY:=Network
  TITLE:=Central Management Agent bootstrap/reinstall hook
  URL:=https://openwrt-controller.oxl.app
  PKGARCH:=all
endef

define Package/controller-agent-bootstrap/description
  Reinstall/upgrade bootstrap for the controller-agent package. Ships the init
  script and reinstall script that survive a sysupgrade, kept independent of
  controller-agent so the agent package can be removed/reinstalled/upgraded
  without ever touching its own bootstrap. It is deliberately NOT version-pinned:
  the latest version is always safe to install. The stable entry point the
  controller uses for agent upgrades is:
  /etc/init.d/controller-agent-bootstrap start
endef

define Build/Configure
endef

define Build/Compile
endef

define Package/controller-agent-bootstrap/install
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_DIR) $(1)/usr/sbin
	$(INSTALL_DIR) $(1)/usr/lib/controller-agent-bootstrap
	$(INSTALL_DIR) $(1)/lib/upgrade/keep.d

	$(INSTALL_BIN) ./files/etc/init.d/controller-agent-bootstrap $(1)/etc/init.d/controller-agent-bootstrap
	$(INSTALL_BIN) ./files/usr/sbin/controller-agent-bootstrap.sh $(1)/usr/sbin/controller-agent-bootstrap.sh
	$(INSTALL_DATA) ./files/lib/upgrade/keep.d/controller-agent-bootstrap $(1)/lib/upgrade/keep.d/controller-agent-bootstrap

	echo "$(PKG_VERSION)" > $(1)/usr/lib/controller-agent-bootstrap/version

	chmod 755 $(1)/etc/init.d/controller-agent-bootstrap
	chmod 755 $(1)/usr/sbin/controller-agent-bootstrap.sh
	chmod 644 $(1)/usr/lib/controller-agent-bootstrap/version
endef

# Enable the init script (create its /etc/rc.d/ enabled-state symlink) but do NOT
# start it: OpenWrt's default_postinst would otherwise run `start` at install
# time, i.e. inside the very apk transaction that is still installing
# controller-agent (this package is its dependency) - re-running apk from within
# apk and against a half-installed controller-agent. The script runs at boot
# (START=98, kept across sysupgrade) and on demand via the `start` action.
define Package/controller-agent-bootstrap/postinst
#!/bin/sh
/etc/init.d/controller-agent-bootstrap enable 2>/dev/null || true
exit 0
endef

$(eval $(call BuildPackage,controller-agent-bootstrap))
