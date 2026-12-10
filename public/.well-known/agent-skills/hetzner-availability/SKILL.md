---
name: hetzner-availability
description: Answer whether a Hetzner Cloud server type is orderable in a location right now, and how often it comes back, from ServerSnag's public read API. Use when someone asks if a Hetzner type (cax21, ccx33, cx23...) is sold out, where it is in stock, or how to get told when it returns.
---

# Hetzner Cloud availability

ServerSnag polls the Hetzner Cloud API every few seconds and serves the result as JSON. No key needed.

Base URL: `https://api.serversnag.com/api/v1`

## Is a server type orderable now?

Make one request. Don't poll: if a person wants to know when it returns, set up an alert (below).

```
GET https://api.serversnag.com/api/v1/server-types/{name}
```

`{name}` is Hetzner's lowercase type name, such as `cax21`. An unknown name answers 404.

The response has `server_type` (specs) and `cells`, one per location that sells it:

| Field | Meaning |
|---|---|
| `location` | Hetzner location code, such as `fsn1`, `nbg1` or `hel1` |
| `available` | Hetzner reports the type orderable there |
| `changed_at` | When `available` last changed |
| `last_available_at` | The last time it was seen orderable; `null` if never |
| `stock` | `available`, `low`, `unavailable` or `unknown`; absent when the provider states none |
| `lead_time` | The provider's wording when delivery is not immediate; absent otherwise |
| `price_monthly` | Monthly price as the provider reports it (a decimal string) |
| `price_label` | The same price ready to show, such as `€5.99/mo`; empty when there is none |
| `order_url` | The Hetzner Console page that orders this type in this location |
| `command` | An `hcloud server create` command for it |

`stats` gives, per location, `times_orderable` (how often it became orderable in the last 30 days) and `median_window_minutes` (how long it typically stayed orderable). Use them to tell someone whether waiting is realistic.

For every type and location at once:

```
GET https://api.serversnag.com/api/v1/availability
```

It returns `locations` (code, city, country), `server_types`, `cells` with the fields above, `checked_at`, `stale`, a one-line `verdict`, the `currency` of every price (such as `EUR`) and `price_note`, which says whether the price includes VAT.

## How to report it

- Say "Hetzner reports it orderable", not "it is in stock". Hetzner's flag can be ahead of or behind what an order accepts: it means "worth trying now", not a guarantee.
- After `/availability`, quote its `checked_at`, so the reader knows how fresh the answer is.
- If `stale` is true, ServerSnag has not reached Hetzner since `checked_at`: say availability is unknown and quote `checked_at`.
- When it is orderable, give the `order_url`, and `median_window_minutes` if the person asks how long they have.

## OVHcloud

Add `?provider=ovh` to either call for OVHcloud's Eco dedicated servers (Kimsufi, So you Start, Rise). Plans are named by code, such as `24sk102`. Available there means the plan's default configuration can be delivered in that datacenter within 24 hours. The price is per month for that configuration, in euros including Irish VAT (23%), without OVH's one-off setup fee. `GET /providers` lists the providers the API tracks.

## Alerts

If you have the ServerSnag MCP server (`https://mcp.serversnag.com/mcp`, no key), call `prepare_alert`. It creates nothing: it returns a link that opens https://serversnag.com/ with the form filled in. Give the link to the person; they review where alerts go and press "Turn on alerts". The manage link goes to them, never to you.

Prefer ntfy, email or Telegram as the destination. Webhook, Discord and Slack targets are secret URLs that pass through chat history.

Without the MCP server, send the person to https://serversnag.com/ to pick server types and locations. Alerts arrive within seconds by Telegram, browser push, email, ntfy, Discord, Slack or webhook. They are free and need no account.

## Errors

- `429`: too many requests from your address. Wait and retry; don't loop.
- `404`: unknown server type or provider.
