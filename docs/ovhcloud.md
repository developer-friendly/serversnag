# OVHcloud

`PROVIDERS=hetzner,ovh` also tracks OVHcloud's Eco dedicated servers: the Kimsufi, So you Start
and Rise ranges (`OVH_RANGES`). It is off by default and needs no account: it reads two public
endpoints of OVH's API.

- **Available** means the plan's default configuration, the one its advertised price buys, can be
  delivered in that datacenter within 24 hours. A dearer configuration in stock does not count.
  When OVH states a lead time, alerts and the API pass it on.
- **The price** is per month for the default configuration, in euros, including Irish VAT (23%):
  the catalogue read is the one of OVH's Irish subsidiary. OVH also charges a one-off setup fee,
  which is not shown.
- **Polling** is once a minute by default (`OVH_POLL_INTERVAL_SECONDS`, 30 to 3600). Each poll
  downloads OVH's whole availability list, about 5 MB before compression, and the catalogue (about
  12 MB) is read again every 12 hours. OVH documents no rate limit for these endpoints.
- **The site does not show OVH yet.** Its board is at `/api/v1/availability?provider=ovh`, and an
  alert is set up through the API with `"provider": "ovh"` on the watch. Alerts name a plan by its
  code (`24sk102`) and link to its page on OVH's site.
- **If you alert on stale polls**, group by the `provider` label of
  `serversnag_last_poll_success_timestamp_seconds` and give each provider a threshold above its own
  interval. A rule that takes the freshest poll of any provider would let a healthy OVH poller
  hide a dead Hetzner one.
