.. _usage_install:

.. |setup_basic| image:: ../_static/img/setup_basic.svg
   :class: wiki-img-sm

.. |setup_with_proxy| image:: ../_static/img/setup_with_proxy.svg
   :class: wiki-img-sm


.. include:: ../_include/head.rst

================
2 - Installation
================

Setup Decisions
###############

Proxy Usage
***********

No Proxy
========

You do not have to use a reverse-proxy.

|setup_basic|

With Proxy
==========

But we recommend using a reverse-proxy like Nginx or HAProxy in-front of the OpenWRT-Controller services for some added security.

We do not recommend opening-up any controller-ports to the public internet, but if you need to do so it is essential to add that proxy-layer for security-filtering!

|setup_with_proxy|

Example config: `Nginx <https://github.com/O-X-L/openwrt-controller/tree/latest/examples/nginx.conf>`_, `HAProxy <https://github.com/O-X-L/openwrt-controller/tree/latest/examples/haproxy-minimal.cfg>`_


Containerized or Locally
************************

The OpenWRT-Controller can be run locally as a service on a Linux server or containerized.

----

Setup
#####

Methods
*******

Decide on the setup-kind you want:

.. example:: Method 1: Containerized - built locally
   :collapsible:


      Running the OpenWRT-Controller as container using Docker or Podman with a locally built container-image.


.. example:: Method 2: Locally as Service
   :collapsible:

      Running the OpenWRT-Controller directly on a Linux server as a systemd service.

      Using an unprivileged service-user.

.. example:: Method 3: Containerized - prebuilt image
   :collapsible:

      .. warning::

          This method is not yet stable! Only for testing purposes!

      Running the OpenWRT-Controller as container using Docker or Podman with a pre-built image: `oxlorg/openwrt-controller <https://hub.docker.com/r/oxlorg/openwrt-controller/tags>`_


.. example:: Method 4: Simple Home-Setup (on-demand)
   :collapsible:

      Download (or build) the binary once, then start the controller **only when needed**.
      For example to onboard a new Wifi-AccessPoint or change the Wifi/config.

      The applied config lives on each device, so they keep working while the controller is stopped.

      You start it again just to manage them.

      The controller can be started simply by running one CLI-command and storing the data under your home-directory.


Dependencies
************

**All Methods:**

* A DNS-hostname/record devices can reach.

  It will have to stay the same after onboarding devices!
  
  *Note: migrating to a new DNS later on is possible but currently requires manual changes to the config of each existing device*

* Ports open towards the network:

  * ``8443/tcp`` (*WebUI / API*)
  * ``8883/tcp`` (*MQTT for device-control*)
  * ``8444/tcp`` (*APK package-repository - optional; see* :ref:`Local APK-Repository <usage_internal_apk_repo>`)
  * ``8445/tcp`` (*HTTP Listener for Firmware-Download*)

  *Note: ports can be changed - see* :ref:`Configuration <usage_config>`

  *Note: migrating to new MQTT/APK-Repo ports later on is possible but currently requires manual changes to the config of each existing device*

* Devices need internet access during onboarding, firmware- & agent-upgrade:

  * To install the ``controller-agent`` dependencies from the official OpenWrt APK feeds.

    Note: You could theoretically pre-install these dependencies in custom firmware-images.

  * To install the ``controller-agent`` package itself from the project's **public apk repository** (GitHub, Codeberg or openwrt-controller.oxl.app).

    Note: You are able to setup an internal APK-repository mirror that contains the ``controller-agent`` package(s).
    See: :ref:`Local APK-Repository <usage_internal_apk_repo>`.

----

**For specific Methods:**

.. example:: Method 1: Containerized - built locally
   :collapsible:

      You will need either:
      
      * A Linux server (like `Debian Linux <https://www.debian.org/CD/netinst/>`_) with `Docker <https://docs.docker.com/engine/install/debian/>`_ or `Podman <https://podman.io/docs/installation#installing-on-linux>`_ installed.
      * A `container-orchestration solution <https://www.redhat.com/en/topics/containers/what-is-container-orchestration>`_ of your choice.


.. example:: Method 2: Locally as Service
   :collapsible:

      You will need a Linux server with systemd (like `Debian Linux <https://www.debian.org/CD/netinst/>`_).

.. example:: Method 3: Containerized - prebuilt image
   :collapsible:

      .. warning::

          This method is not yet stable! Only for testing purposes!

      You will need either:

      * A Linux server (like `Debian Linux <https://www.debian.org/CD/netinst/>`_) with `Docker <https://docs.docker.com/engine/install/debian/>`_ or `Podman <https://podman.io/docs/installation#installing-on-linux>`_ installed.
      * A `container-orchestration solution <https://www.redhat.com/en/topics/containers/what-is-container-orchestration>`_ of your choice.

.. example:: Method 4: Simple Home-Setup (on-demand)
   :collapsible:

      You need to run the executable on a Linux system like Ubuntu, Debian, etc.

      That's it.

----

Preparation
***********

.. example:: Method 1: Containerized - built locally
   :collapsible:

      If you run the container on a single-host setup the config and data-directories have to be created:

      .. code-block:: bash

          mkdir -p /var/local/openwrt-controller/ /etc/openwrt-controller
          chown -R 10000:10000 /var/local/openwrt-controller/
          chmod 700 /var/local/openwrt-controller/ /etc/openwrt-controller


.. _usage_install_build_svc_local:

.. example:: Method 2: Locally as Service
   :collapsible:

      **Download or Build the binary:**

      * **Download**: You can download pre-built binaries from the `GitHub Releases <https://github.com/O-X-L/openwrt-controller/releases>`_ - be sure to decompress/unpack it

      * **Build locally** - Requires `Go(lang) <https://go.dev/doc/install>`_ and `NodeJS <https://nodejs.org/en/download>`_:

        .. code-block::

              git clone https://github.com/O-X-L/openwrt-controller
              cd openwrt-controller

              # optional - to select specific version:
              git tag  # list
              git checkout <tag>

              make local_build_frontend   # WebUI into server/backend/web/dist
              make local_build_server     # binary into build/openwrt-controller

      * **Build inside temporary container** - Requires `Docker <https://docs.docker.com/engine/install/debian/>`_ or `Podman <https://podman.io/docs/installation#installing-on-linux>`_:


        .. code-block::

              git clone https://github.com/O-X-L/openwrt-controller
              cd openwrt-controller

              # optional - to select specific version:
              git tag  # list
              git checkout <tag>

              docker build --network=host -t openwrt-controller .
              mkdir -p build
              docker create --name openwrt-controller-build openwrt-controller
              docker cp openwrt-controller-build:/usr/local/bin/controller $(pwd)/build/openwrt-controller
              docker rm openwrt-controller-build

.. example:: Method 3: Containerized - prebuilt image
   :collapsible:

      .. warning::

          This method is not yet stable! Only for testing purposes!

      If you run the container on a single-host setup the config and data-directories have to be created:

      .. code-block:: bash

          mkdir -p /var/local/openwrt-controller/ /etc/openwrt-controller
          chown -R 10000:10000 /var/local/openwrt-controller/
          chmod 700 /var/local/openwrt-controller/ /etc/openwrt-controller


.. _usage_install_build_simple_local:

.. example:: Method 4: Simple Home-Setup (on-demand)
   :collapsible:

      Download the pre-built binary/executable from the `GitHub Releases <https://github.com/O-X-L/openwrt-controller/releases>`_ for your Linux system & decompress/unpack it.

      Optionally - move the binary:

      .. code-block:: bash

          mkdir -p ~/.local/bin

          # here we assume the file-name in your downloads-folder - change it to how it is really named!
          mv ~/Downloads/openwrt-controller ~/.local/bin/openwrt-controller

          chmod 755 ~/.local/bin/openwrt-controller

      And create the data-directory & config-file:

      .. code-block:: bash

          mkdir -p ~/.local/openwrt-controller
          chmod 700 ~/.local/openwrt-controller

          echo "OWC_PATH_DATA=$HOME/.local/openwrt-controller" > ~/.config/openwrt-controller
          chmod 600 ~/.config/openwrt-controller

          # sets login for "admin" to password "ChangeMe4fterFirst-Login"
          echo 'OWC_INITIAL_ADMIN_PWD_HASH=$argon2d$v=19$m=65536,t=3,p=2$Jo/W8NqR5cGRoJjKGbz1gA$+rEoESBfp0rEW10QP/K/RmM9KS6WW0uztC+WNE1Y4aI' >> ~/.config/openwrt-controller

          # you will need it for adding devices to the controller
          echo "OWC_DEVICE_ONBOARDING_PASSPHRASE=$(openssl rand -hex 15)" >> ~/.config/openwrt-controller

          # devices will have to be able to connect to this DNS/IP (optimally you have a DHCP reservation set-up for you computer)
          echo "OWC_DEVICE_CONTROLLER_ENDPOINT=<YOUR-COMPUTER-IP>" >> ~/.config/openwrt-controller

          # and optionally lower the monitoring-interval
          echo "OWC_MONITOR_INTERVAL_SEC=3600" >> ~/.config/openwrt-controller
          echo "OWC_MONITOR_WIRELESS_INTERVAL_SEC=3600" >> ~/.config/openwrt-controller

----

Install
*******

.. _usage_install_ct_local:

.. example:: Method 1: Containerized - built locally
   :collapsible:

      Build the single container:

      .. code-block:: bash

          git clone https://github.com/O-X-L/openwrt-controller /var/lib/openwrt-controller
          cd /var/lib/openwrt-controller
          docker build --network=host -t openwrt-controller .

          # to update:
          cd /var/lib/openwrt-controller
          git pull

          # to select specific version:
          git tag  # list
          git checkout <tag>

      Start it:

      .. code-block:: bash

          docker run -d --name openwrt-controller --restart always \
            -p 8443:8443 -p 8883:8883 -p 8445:8445 \
            -v /var/local/openwrt-controller:/data \
            --env-file /etc/openwrt-controller/config \
            openwrt-controller


      All data is stored in the ``/data`` volume (``/var/local/openwrt-controller/`` directory).

      See :ref:`Configuration <usage_config>` for the required settings to write into the file ``/etc/openwrt-controller/config``.


.. _usage_install_svc_local:

.. example:: Method 2: Locally as Service
   :collapsible:

      * Create the service user, install the binary and its directories:

        .. code-block:: bash

          # move or transfer (scp) the built binary to the final location:
          mv ./build/openwrt-controller /usr/local/bin/openwrt-controller
          chmod 755 /usr/local/bin/openwrt-controller

          # add serviceuser and create directories
          useradd --system --shell /usr/sbin/nologin openwrt-controller
          mkdir -p /var/local/openwrt-controller /etc/openwrt-controller
          chown -R openwrt-controller:openwrt-controller /var/local/openwrt-controller
          chmod 700 /var/local/openwrt-controller /etc/openwrt-controller

        Note: All data is stored in the ``/var/local/openwrt-controller/`` directory.

      * See :ref:`Configuration <usage_config>` for the required settings to write into the file ``/etc/openwrt-controller/config``.

      * Create the systemd unit ``/etc/systemd/system/openwrt-controller.service``:

          .. code-block:: bash

              [Unit]
              Description=OpenWRT Controller
              Documentation=https://openwrt-controller.oxl.app
              Documentation=https://github.com/O-X-L/openwrt-controller
              Documentation=https://codeberg.org/OXL/openwrt-controller
              After=network-online.target
              Wants=network-online.target

              [Service]
              Type=simple
              User=openwrt-controller
              Group=openwrt-controller
              EnvironmentFile=/etc/openwrt-controller/config
              ExecStart=/usr/local/bin/openwrt-controller
              Restart=on-failure
              RestartSec=5
              NoNewPrivileges=true
              ProtectSystem=full

              [Install]
              WantedBy=multi-user.target

      * Enable and start the service:

        .. code-block:: bash

          systemctl daemon-reload
          systemctl enable --now openwrt-controller.service

      * Check that the controller is up-and-running:

        .. code-block:: bash

          systemctl status openwrt-controller.service
          journalctl -u openwrt-controller -f
          curl -k https://localhost:8443/healthz

.. example:: Method 3: Containerized - prebuilt image
   :collapsible:

      .. warning::

          This method is not yet stable! Only for testing purposes!

      Start it:

      .. code-block:: bash

          docker run -d --name openwrt-controller --restart always \
            -p 8443:8443 -p 8883:8883 -p 8445:8445 \
            -v /var/local/openwrt-controller:/data \
            --env-file /etc/openwrt-controller/config \
            oxlorg/openwrt-controller:latest


      All data is stored in the ``/data`` volume (``/var/local/openwrt-controller/`` directory).

      See :ref:`Configuration <usage_config>` for the required settings to write into the file ``/etc/openwrt-controller/config``.

.. example:: Method 4: Simple Home-Setup (on-demand)
   :collapsible:

      Run it only when you need to manage devices:

      .. code-block:: bash

          ~/.local/bin/openwrt-controller --config ~/.config/openwrt-controller
          # press CTRL+C to exit
