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
- **The site shows OVH.** Its board is at `/ovh/` on the site, with alerts set up from the form
  there. The API has it at `/api/v1/availability?provider=ovh`, and an alert can also be set up
  through the API with `"provider": "ovh"` on the watch. Alerts name the server
  (`KS-1`) and link to its page on OVH's site. Watches and the API still use the plan code
  (`24sk102`).
- **Servers and plan codes.** OVH sells one server under several plan codes, one for each
  datacenter group it ships from. The verdict sentence counts servers, the rows of
  `groups` ("11 of 43 servers are orderable right now." is an example). `server_types` and
  `GET /providers` count plan codes, which are more.
- **`groups`** is the board ready to draw, and the API decides all of it:
  - **Ranges.** One group for each range that has servers: `id`, `name`, `summary` ("16 servers ·
    3 orderable"), `priced` and `locations`, the datacenter codes where any of its servers has a
    cell, in board order. A server in none of the three ranges goes in a last group whose
    `id` and `name` are its category as OVH's catalogue gives it, or `other` when it has none.
  - **Rows.** One row for each server name, with the plan codes folded in: `name` ("KS-1"),
    `specs`, `price`, `orderable` and `server_types`, the row's plan codes in ascending order.
    Two plan codes of one name that share a datacenter are not folded: each is a row of its own,
    named with its plan code ("KS-2 (24sk202-sgp)").
  - **Order.** Rows run cheapest first, then by name. A server with no price comes last.
  - **Price.** The lowest price among the row's cells ("€20.90"), or "from €67.64" when its cells
    differ.
  - **Orderable.** A cell of the row is available and the board is not stale.
  - **MCP.** `get_availability` has no `groups`, because it filters and caps its cells. Its cells
    carry `state`.
- **To watch a server in any datacenter**, send one `*` watch for each entry of the row's
  `server_types`.
- **`state`** is on every cell, so a client never combines `available`, `stock` and `lead_time`:
  - `in_stock`: orderable now.
  - `low`: orderable now, little left.
  - `unconfirmed`: a cell that was orderable stays orderable for up to an hour after OVH stops
    stating its stock, and reads `unconfirmed` while it is kept. After the hour it is no longer
    orderable, and while OVH still does not state its stock it reads `unknown`.
    On a stale board (below) every orderable cell reads `unconfirmed`.
  - `later`: not orderable now; it ships after a lead time (`lead_time`, "72H").
  - `unknown`: not orderable as far as known, but OVH did not say it is sold out.
  - `sold_out`: not orderable.
- **The stream's `change` event** carries the cell and its `state`, not `groups`. A row's
  `orderable` and `price` and a group's `summary` are refreshed by the next `snapshot` event or
  `GET /availability`; a client takes them from there and never recomputes them.
- **A stale board** (OVH has not answered for a while) marks its available cells `unconfirmed`
  and no row orderable, and every summary counts 0 orderable. `available` keeps the last known
  value. Cells that are not available keep their state.
- **`provider_name`, `order_label`, `price_note` and `alert_note`** are on `GET /availability`,
  on the stream's `snapshot` event and on MCP `get_availability`. `GET /server-types/{name}`,
  `GET /providers` and MCP `get_server_type` do not carry them. They are sentences for people,
  written for the provider: "OVHcloud", "Order at OVHcloud", the price note ("The price includes
  Irish VAT. OVHcloud's one-off setup fee is not shown.") and what an alert means. Hetzner's alert
  note is empty; its price note follows the account its token belongs to ("The price excludes
  VAT.", or "The price includes 19% VAT.").
- **Prices read the same for every provider.** The board carries `currency`, the ISO code of every
  price on it ("EUR"), and each cell carries `price_label`, its `price_monthly` ready to show
  ("€20.90/mo"). A group is `priced` when a row of it has a price. Until a provider has said what
  it charges in, `currency` and every label and row price are empty: a currency is never guessed.
  `price_monthly` is always the provider's own figure.
- **The data.** Paris's three zones (`eu-west-par-a`, `-b`, `-c`) read city Paris, country FR. A
  plan's `category` follows the first word of its name (KS, SYS, RISE), so SYS-6 is So you Start.
  A plan sold without data disks reports its system disks as its disk (for example RISE-7).
- **If you alert on stale polls**, group by the `provider` label of
  `serversnag_last_poll_success_timestamp_seconds` and give each provider a threshold above its own
  interval. A rule that takes the freshest poll of any provider would let a healthy OVH poller
  hide a dead Hetzner one.
