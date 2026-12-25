.. _usage_backup:

.. include:: ../_include/head.rst

=================
Controller Backup
=================

See also: `Example for a backup-script <https://github.com/O-X-L/openwrt-controller/blob/latest/examples/backup-script.sh>`_

----

Data Files
**********

The controller stores its data inside the ``OWC_PATH_DATA`` directory. By default: ``/var/local/openwrt-controller/``.

For a containerized setup this is the ``data`` volume.

You might also want to back-up the configuration-directory: ``/etc/openwrt-controller/``.

Example:

.. code-block:: bash

    tar -cJf /var/backups/openwrt-controller.tar.xz /var/local/openwrt-controller/ /etc/openwrt-controller/
    chmod 600 /var/backups/openwrt-controller.tar.xz


Database
********

SQLite
======

To create a safe and consistent backup of a SQLite database you either have to:

* have the ``sqlite3`` cli-application installed

    Example:

    .. code-block:: bash

        apt install sqlite3

* stop the controller-service beforehand & start it again after it finished

    Examples:

    .. code-block:: bash

        # local system-service
        systemctl stop openwrt-controller.service

        # local docker container
        docker stop openwrt-controller

        # local podman container
        podman stop openwrt-controller

    And simply replace ``stop`` with ``start`` to start it again.

When using SQLite as database-engine you can then simply copy the database-file:

.. code-block:: bash

    # when "sqlite3" app is installed
    sqlite3 /var/local/openwrt-controller/controller_sqlite.db ".backup '/var/backups/openwrt-controller.db'"

    # or when service is stopped:
    cp /var/local/openwrt-controller/controller_sqlite.db /var/backups/openwrt-controller.db

    xz -6 -T4 /var/backups/openwrt-controller.db
    chmod 600 /var/backups/openwrt-controller.db.xz


Postgresql
==========

A psql backup is possible without stopping the controller service.

When using postgresql as database-engine you need to dump the database to a file:

.. code-block:: bash

    runuser -u postgres -- pg_dump -Fc openwrt-controller | xz -6 -T4 > /var/backups/openwrt-controller.db.xz
    chmod 600 /var/backups/openwrt-controller.db.xz


You can also run it on a schedule (cron):

.. code-block:: bash

    crontab -e

    # add for a daily backup (overwrites the last one) at 0500 system-time
    0 5 * * * /bin/bash -c "runuser -u postgres -- pg_dump -Fc openwrt-controller | xz -6 -T4 > /var/backups/openwrt-controller.db.xz && chmod 600 /var/backups/openwrt-controller.db.xz"
