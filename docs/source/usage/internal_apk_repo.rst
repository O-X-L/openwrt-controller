.. _usage_internal_apk_repo:

.. |webui_apkrepo_dark| image:: ../_static/img/webui_apkrepo_dark.webp
   :class: wiki-img-dark

.. |webui_apkrepo_light| image:: ../_static/img/webui_apkrepo_light.webp
   :class: wiki-img-light


.. include:: ../_include/head.rst

=======================
Internal APK-Repository
=======================

.. note::

  Most users will not need this!
  
  If you have NO problem with using the public APK-repository mirror(s), you can simply ignore this option.

By default the controller onboards devices from the project's **public
apk-repository**, served as static files from GitHub or Codeberg (see
:ref:`Configuration <usage_config>` - ``OWC_REPO_MIRROR``). Most setups need
nothing else; the public repository is a plain git repo, so there is no
dedicated web-server to run or single point of failure.

You only need a **local apk-repository** when you want to:

* run a fully self-sustained / offline setup (no dependency on GitHub/Codeberg/openwrt-controller.oxl.app),
* serve the packages from your own infrastructure (e.g. behind an internal CA), or
* sign the packages with **your own** key instead of the project's.

A repository is just a directory of files served over HTTPS:

.. code-block:: text

    packages.adb                                  signed apk index
    controller-agent-<version>-r<revision>.apk             the agent package
    controller-agent-bootstrap-<version>-r<revision>.apk   the bootstrap (upgrade/reinstall) package
    signing.crt                                   the repo-signing public key
    setup.sh / update_repo.sh                     onboarding / repo-update scripts

You can either **sync** the pre-built packages from a public mirror (no build
tooling needed) or **build** them yourself.

----

Getting the packages
********************

Both ways use ``scripts/build_local_apk_repo.sh``, which publishes everything
into the directory the controller serves (``OWC_PATH_APKREPO``, by default
``/var/www/openwrt_controller_repo/``).

Option 1 - Sync from a public mirror (recommended)
==================================================

Downloads the pre-built, project-signed packages from the mirror you selected
in ``OWC_REPO_MIRROR``. No Docker/Podman and no build toolchain are required.

.. code-block:: bash

    cd /var/lib/openwrt-controller
    bash scripts/build_local_apk_repo.sh sync

Option 2 - Build the packages yourself
======================================

Builds the ``controller-agent`` package and a signed index from source, signed
with **your own** key. This requires a containerization engine (Docker or
Podman) and the OpenWrt SDK (downloaded automatically on first use).

.. code-block:: bash

    cd /var/lib/openwrt-controller
    bash scripts/build_local_apk_repo.sh build

The signing keypair is generated on first use and kept in
``/etc/openwrt-controller/``. Only the public half is published. Never rotate
the key once devices are onboarded - a new key would invalidate every
already-onboarded device.

----

Serving the repository
**********************

Controller-hosted (simplest)
============================

The controller serves the repository itself on ``OWC_REPO_LISTENER`` (port
``8444``), reusing the same TLS certificate as the API. Point ``OWC_PATH_APKREPO``
at the built directory and set:

.. code-block:: bash

    OWC_REPO_URL=https://<endpoint>:8444
    OWC_REPO_CA_FILE=/var/local/openwrt-controller/pki/ca.crt

External web-server
===================

Alternatively serve the directory with nginx (or any HTTPS server) and set
``OWC_REPO_URL`` to that URL. When the server uses a self-signed or internal
certificate, also set ``OWC_REPO_CA_FILE`` so the onboarding command embeds it
as the repo's TLS trust anchor.

----

Configuring the controller
**************************

* **OWC_REPO_URL** - base URL of your local repository. Setting it switches
  the controller from the public repository to yours.
* **OWC_REPO_SIGNING_PUBKEY** - base64 signing public key of the repository.
  Only needed when you **build** your own packages (``build`` mode). Leave it
  unset to keep the project's public key - correct for a synced mirror.
* **OWC_REPO_CA_FILE** - path to the CA certificate the repository is served
  with, when that is a self-signed/internal CA.
* **OWC_REPO_LISTENER** / **OWC_PATH_APKREPO** - where the controller serves
  the repository itself.

See :ref:`Configuration <usage_config>` for the full reference. After changing
any repository setting, restart the controller so new onboarding commands use
it.

|webui_apkrepo_dark|

|webui_apkrepo_light|

----

Verifying
*********

From a device (or any host that can reach the repository):

.. code-block:: bash

    curl --insecure -v https://<endpoint>:8444/packages.adb
    curl --insecure -v https://<endpoint>:8444/setup.sh

Both must be reachable before you onboard a device.

----

Keeping it up to date / changing the repository
***********************************************

When you upgrade the controller, re-run ``scripts/build_local_apk_repo.sh``
(``sync`` or ``build``) so the new, compatible agent packages are available.
The repository keeps **all** published package versions, so a controller
release always finds the version it is compatible with (see
:ref:`Device Onboarding <usage_device_onboarding>`).

Already-onboarded devices keep the repository URL and signing key on disk. To
move them to a new repository (new domain, new key or new certificate), update
the repository server-side and run ``update_repo.sh`` on each device - see
``docs_dev/Install.md`` ("How-to change the Repository").
