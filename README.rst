.. |tech_stack| image:: https://skillicons.dev/icons?i=go,svelte,tailwind,lua
   :class: wiki-img-xs


.. |docs_uptime_badge| image:: https://status.oxl.at/api/v1/endpoints/1--oxl_openwrt-controller-docs/uptimes/30d/badge.svg
   :class: wiki-img-xs
   :target: https://status.oxl.at/endpoints/1--oxl_openwrt-controller-docs
   :alt: Docs Uptime

OpenWRT Controller
##################

Intro
*****

The controller manages OpenWRT devices from one server.

.. note::

  Currently this project is focused on controling wireless-accesspoint devices.

* **Controller (server)**:

  A single `golang <https://go.dev/>`_ binary running the HTTPS API, the WebUI and an `embedded MQTT broker <https://github.com/mochi-mqtt/server>`_. Backed by SQLite or Postgres.

  The modern WebUI is built using `SvelteJS <https://svelte.dev/>`_, `TailwindCSS <http://tailwindcss.com/>`_ and `shadcn components <https://ui.shadcn.com/>`_.

* **Agent (device)**:

  A small & simple Lua service (``controller-agent``) on each device, that utilizes the `lua-eco <https://github.com/zhaojh329/lua-eco>`_ library.

|tech_stack|

----

Documentation
*************

See: `openwrt-controller.oxl.app <https://openwrt-controller.oxl.app>`_

|docs_uptime_badge|

----

LLM/AI Usage
************

LLM's were/are used to speed-up the development of this project.

But the system-design, tech-stack, topology and high-level planning is done by humans.

All changes are reviewed in detail & tested manually.

Unit- & integration-tests are used to easily test for regressions and edge-case issues of changes.

See also: `Developer Docs <https://github.com/O-X-L/openwrt-controller/blob/latest/docs_dev/>`_
