<p align="center">
  <img src="public/icons/icon-192.png" alt="" width="96" height="96">
</p>

<h1 align="center">ServerSnag</h1>

<p align="center">
  <strong>Alerts you within seconds when Hetzner Cloud reports a sold-out server type orderable again. Free, no account, and it reaches you on Telegram, browser push, email, ntfy, Discord, Slack or a webhook.</strong>
</p>

<p align="center">
  <a href="https://github.com/developer-friendly/serversnag/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/developer-friendly/serversnag/ci.yml?branch=main&label=CI&logo=githubactions&logoColor=white&style=flat-square"></a>
  <a href="https://github.com/developer-friendly/serversnag/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/developer-friendly/serversnag?label=release&logo=github&style=flat-square"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/developer-friendly/serversnag?style=flat-square"></a>
  <a href="https://developer.mend.io/github/developer-friendly/serversnag"><img alt="Renovate" src="https://img.shields.io/badge/renovate-enabled-1f8b4c?logo=renovatebot&logoColor=white&style=flat-square"></a>
  <br>
  <a href="https://serversnag.com"><img alt="serversnag.com" src="https://img.shields.io/website?url=https%3A%2F%2Fserversnag.com&label=serversnag.com&style=flat-square"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/developer-friendly/serversnag?logo=go&logoColor=white&style=flat-square"></a>
  <a href="#agents"><img alt="MCP server" src="https://img.shields.io/badge/MCP-server-5b3cc4?style=flat-square"></a>
  <a href="#how-it-works"><img alt="No account" src="https://img.shields.io/badge/account-none-2ea44f?style=flat-square"></a>
  <a href="#verify-a-release"><img alt="Releases signed with cosign" src="https://img.shields.io/badge/signed-cosign-5b3cc4?logo=sigstore&logoColor=white&style=flat-square"></a>
</p>

When a Hetzner Cloud server type is sold out, the only way to know it is back is to keep checking.
ServerSnag does the checking: it polls Hetzner's API every few seconds and messages you the moment
a server type you watch is orderable again in a location you watch. This repository is the source
of [serversnag.com](https://serversnag.com), where you set the alerts up.

## Quick start

Open [serversnag.com](https://serversnag.com), pick the server types and locations to watch and
where the alerts should go, and turn them on. There is nothing to install and no account to make.

For an agent, add the MCP server at `https://mcp.serversnag.com/mcp` (Streamable HTTP, no key). It
can read the live board and prepare an alert for you to confirm: see [Agents](#agents).

## How it works

One Go binary polls the Hetzner Cloud API (`GET /v1/server_types`) every few seconds with a
read-only token, compares each server type and location with its last known state, and sends an
alert when a pair turns from sold out to orderable. A static Vue site shows the live board and
sets up alerts.

- **No account.** Every alert set is controlled by a manage link; every message carries a stop link.
- **Calm by design.** A pair that flickers within 60 seconds counts as one comeback, each
  destination gets at most 6 alerts per pair an hour, and a response that changes more than 10
  pairs at once is confirmed by the next poll before anyone is alerted.
- **An indicator, not a guarantee.** Hetzner's availability flag can be ahead of or behind what
  an order accepts. An alert means "worth trying now".
- **Unknown when unchecked.** If a provider has not answered for 90 seconds (or three poll
  intervals, if longer), the board, API and MCP say availability is unknown and give the last
  successful check, rather than showing old stock as current.

## Agents

An anonymous MCP server runs at `https://mcp.serversnag.com/mcp` (Streamable HTTP, no key, no
account). Its four tools are `get_availability`, `get_server_type`, `list_providers` and
`prepare_alert`. It is listed in the official MCP registry as
`io.github.developer-friendly/serversnag`.

Agents prepare, you confirm: `prepare_alert` creates nothing and returns a link you open to review
and turn the alert on.

Setup steps for each assistant are at [serversnag.com/docs/mcp/](https://serversnag.com/docs/mcp/).

It is off unless `MCP_BASE_URL` is set (the MCP host, such as `https://mcp.example.com`).
`MCP_RATE_PER_MINUTE` (default 600) limits requests per client address. Self-hosters: leave
`MCP_BASE_URL` unset to keep it off. If you turn it on, your proxy must preserve the `Host` header
and set `CF-Connecting-IP`.

## What is stored

The schema is in [`internal/storage/migrations`](internal/storage/migrations): the destinations
you add and what they watch, the server type catalogue, the last known state of each server type
and location, availability events, delivery records, an offer history, and counters for the
spam check and the daily email cap. There are no user accounts and no passwords. Deleting your
alerts from the manage link removes them at once.

## Configuration

Everything is an environment variable.
[`contrib/systemd/serversnag.env.example`](contrib/systemd/serversnag.env.example) lists every
one with its meaning and default. Telegram, email and browser push turn on when their settings are
present; ntfy, Discord, Slack and webhooks need none.

`PROVIDERS` lists the providers an instance tracks: `hetzner` (the default) and `ovh`. The API
answers for Hetzner unless a request names another with `?provider=`, and
`GET /api/v1/providers` lists the ones an instance tracks.

### OVHcloud

`PROVIDERS=hetzner,ovh` also tracks OVHcloud's Eco dedicated servers (Kimsufi, So you Start, Rise).
serversnag.com shows its board at `/ovh/`. It needs no account. What "available" and the price mean, and how to alert on it, is in
[docs/ovhcloud.md](docs/ovhcloud.md).

## Self-hosting

The container image is the whole service: the API and the site it serves, on one port, with the
database in a volume. It is built for `linux/amd64` and `linux/arm64`.

```sh
mkdir serversnag && cd serversnag
curl -fsSLO https://raw.githubusercontent.com/developer-friendly/serversnag/main/contrib/docker/compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/developer-friendly/serversnag/main/contrib/docker/serversnag.env.example
# fill in .env: your Hetzner token and two secrets (openssl rand -hex 32)
docker compose up -d
```

Open <http://localhost:8080>. Things to know when you run your own:

- Use a read-only API token from your own Hetzner Cloud project. The API allows 3,600 requests an
  hour per project. `POLL_INTERVAL_SECONDS` defaults to 2 (it accepts 1 to 60): keep it there or
  higher, and do not share a token between instances.
- `SITE_URL` and `API_BASE_URL` are the address people open; with the image both are the same. Set
  `LEGAL_NAME` and `POSTAL_ADDRESS` if you send email: they are printed in every message. None of
  them has a default.
- The image names no operator. It has no privacy or terms page, no analytics and no sitemap: those
  describe one deployment, and are built in only when you say whose. To add yours, build the image
  with the `VITE_*` arguments below. The terms page
  ([`src/pages/TermsPage.vue`](src/pages/TermsPage.vue)) is written for serversnag.com, under
  Estonian law: rewrite it for your own service first.
- Put a proxy that terminates TLS in front before you serve anyone else. `/metrics` and `/readyz`
  answer on the same port as the site: keep them to yourself there.
- Rate limits count per client address, which is the address the connection comes from. Behind a
  proxy that is the proxy, so every visitor shares one budget. Only if nothing but Cloudflare can
  reach the server, set `TRUST_CF_CONNECTING_IP=true`: the address is then read from Cloudflare's
  `CF-Connecting-IP` header, which anyone else could send.
- If you change the code and offer it to others over a network, the license requires you to offer
  them your source.

### Build it yourself

`docker build -t serversnag .` builds the same image. These build arguments say whose site it is;
all are empty by default:

| Argument                                                                                  | What it sets                                                                                                                                  |
| ----------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `VITE_SITE_URL`                                                                           | Where the site is served. Adds `sitemap.xml`, and ships `llms.txt` and `.well-known/`, which are written for serversnag.com: edit them first. |
| `VITE_API_BASE_URL`                                                                       | The API's origin, when it is not the site's own.                                                                                              |
| `VITE_MCP_URL`                                                                            | The MCP address. Adds the docs page.                                                                                                          |
| `VITE_LEGAL_NAME`, `VITE_LEGAL_REGISTRY_CODE`, `VITE_LEGAL_ADDRESS`, `VITE_PRIVACY_EMAIL` | The operator. A name adds the privacy and terms pages.                                                                                        |
| `VITE_POSTHOG_KEY`, `VITE_POSTHOG_HOST`                                                   | PostHog analytics. No key: none.                                                                                                              |

The release binaries carry the API only, for a deployment that hosts the site somewhere else:
build the site with `bun run build` (the same variables, from the environment) and serve `dist/`
from a static host, with a proxy that forwards `/api/` to the binary, plus `/mcp` on the MCP host.
[`contrib/systemd/serversnag.service`](contrib/systemd/serversnag.service) is a hardened unit to
start from, and [`contrib/systemd/serversnag.env.example`](contrib/systemd/serversnag.env.example)
lists every setting.

Besides the release page, the binary is in Homebrew and Nix (Linux and macOS):

```sh
brew install --cask meysam81/tap/serversnag
nix run github:meysam81/nur#serversnag -- --version
```

## Verify a release

Release binaries are built by this repository's release workflow and signed without a long-lived
key. Check a download before you run it:

```sh
gh release download v<version> --repo developer-friendly/serversnag \
  --pattern 'checksums.txt*' --pattern '*_linux_amd64'
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity https://github.com/developer-friendly/serversnag/.github/workflows/release-binaries.yml@refs/heads/main \
  --certificate-github-workflow-repository developer-friendly/serversnag \
  checksums.txt
sha256sum --ignore-missing -c checksums.txt
```

Each release also carries an SPDX SBOM per binary and a build-provenance attestation
(`gh attestation verify <file> --repo developer-friendly/serversnag`).

## Contributing and security

Bug reports and fixes are welcome: [CONTRIBUTING.md](CONTRIBUTING.md) covers running the API and
the site locally and the checks to run before a pull request. Please report vulnerabilities
privately, as [SECURITY.md](SECURITY.md) describes.

## License

Copyright © 2026 Developer Friendly OÜ.

ServerSnag is free software under the [GNU Affero General Public License, version 3](LICENSE).
The bundled IBM Plex fonts are under the [SIL Open Font License](public/fonts/LICENSE.txt).

---

If ServerSnag got you a server, a [star](https://github.com/developer-friendly/serversnag) helps
other people find it. If you want to back the work, you can
[sponsor it](https://github.com/sponsors/meysam81).
