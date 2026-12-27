.. _usage_device_agent_upgrade:

.. include:: ../_include/head.rst

===================
Controller Database
===================

By default the server-side controller-system uses SQLite as a file-based database.

If you have only a few devices that kind of database might work fine for you.
But if you have to manage ~ >10 or want faster query-speeds for the statistics it is recommended to install & configure a Postgresql database instead.

----

Postgresql
**********

This is a very basic example on how to install psql on the same Linux host where the controller service is running.

.. code-block:: bash

    # run with root privileges
    apt install postgresql
    systemctl enable --now postgresql.service

    cd /tmp
    PW="$(openssl rand -hex 24)"

    runuser -u postgres -- psql -v ON_ERROR_STOP=1 <<EOF
    SET password_encryption = 'scram-sha-256';
    CREATE ROLE "openwrt-controller" WITH LOGIN PASSWORD '${PW}';
    CREATE DATABASE "openwrt-controller" OWNER "openwrt-controller" ENCODING 'UTF8' TEMPLATE template0;
    REVOKE ALL ON DATABASE "openwrt-controller" FROM PUBLIC;
    EOF

    # add the settings to the app's config
    cat >> /etc/openwrt-controller/config <<EOF
    OWC_DB_DRIVER=postgres
    OWC_PSQL_HOST=localhost
    OWC_PSQL_PORT=5432
    OWC_PSQL_USER=openwrt-controller
    OWC_PSQL_PASSWORD=${PW}
    OWC_PSQL_DB=openwrt-controller
    OWC_PSQL_SSLMODE=disable
    EOF

    # test the login
    PGPASSWORD="$PW" psql -h localhost -U openwrt-controller -d openwrt-controller -c '\conninfo'

Migrating Data from SQLite
==========================

1. Stop the openwrt-controller service/container.

   Examples:

   .. code-block:: bash

       # local system-service
       systemctl stop openwrt-controller.service

       # local docker container
       docker stop openwrt-controller

       # local podman container
       podman stop openwrt-controller


2. Update the configuration-file for the openwrt-controller to use Postgresql as database.
3. Start the openwrt-controller service/container briefly so it creates the tables.

   Note: When running it as a container you might have to remove & re-create it for the config to be applied!

   .. code-block:: bash

       docker stop openwrt-controller
       docker rm openwrt-controller
       docker run -d ...

   See :ref:`the installation-steps <usage_install_ct_local>` for the full start-command.

4. Stop it again
5. Run `the database-migration script contained in the source-repository <https://github.com/O-X-L/openwrt-controller/blob/latest/scripts/migrate-data-sqlite-to-psql.py>`_:

   .. code-block:: bash

       python3 /var/lib/openwrt-controller/scripts/migrate-data-sqlite-to-psql.py --help

       # supply the path to the database-file and config-file (adjust if you don't use the default paths..)
       python3 /var/lib/openwrt-controller/scripts/migrate-data-sqlite-to-psql.py /var/local/openwrt-controller/controller_sqlite.db --config /etc/openwrt-controller/config

      # wait for it to finish - it should output a summary of the migrated data-entries

6. Move the old SQLite database-file and start the openwrt-controller service/container again.

   .. code-block:: bash

       mv /var/local/openwrt-controller/controller_sqlite.db
       xz /var/backups/openwrt-controller.db
       chown root /var/backups/openwrt-controller.db.xz
       chmod 600 /var/backups/openwrt-controller.db.xz

   For examples on how to start the controller again - see the **stop-commands** shown above and simply replace ``stop`` with ``start``.

----

Backup
******

See: :ref:`Controller Backup <usage_backup>`
