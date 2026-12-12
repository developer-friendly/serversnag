#!/usr/bin/env bash
# Boots the whole stack locally and drives the built site in a real browser:
# fake Hetzner, fake OVHcloud, mailpit, the Go API tracking both, `vite
# preview` with the production CSP, and an HTTPS webhook receiver inside the
# spec. Needs go, bun, mailpit and openssl (the nix dev shell has them); set
# PLAYWRIGHT_BROWSERS_PATH on NixOS.
set -euo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
pids=()
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  rm -rf "$work"
}
trap cleanup EXIT

API_PORT=${E2E_API_PORT:-18080} FAKE_PORT=${E2E_FAKE_PORT:-18090} OVH_PORT=${E2E_FAKE_OVH_PORT:-18091} SITE_PORT=${E2E_SITE_PORT:-14173}
SMTP_PORT=${E2E_SMTP_PORT:-21025} MAILPIT_PORT=${E2E_MAILPIT_PORT:-21026} HOOK_PORT=${E2E_HOOK_PORT:-18443}

# The webhook receiver serves HTTPS with a throwaway cert the API trusts.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj /CN=localhost \
  -addext subjectAltName=DNS:localhost,IP:127.0.0.1 -keyout "$work/key.pem" -out "$work/cert.pem" 2>/dev/null

go build -o "$work/serversnag" .
go build -o "$work/fakehetzner" ./internal/e2e/cmd/fakehetzner
go build -o "$work/fakeovh" ./internal/e2e/cmd/fakeovh
# The site's own settings, as a deployment gives them: the spec walks the
# privacy, terms and docs pages, which a build without these leaves out.
export VITE_LEGAL_NAME="Example Operator" VITE_LEGAL_REGISTRY_CODE="00000000" VITE_LEGAL_ADDRESS="1 Example Street" \
  VITE_PRIVACY_EMAIL="privacy@example.com" VITE_MCP_URL="https://mcp.serversnag.com/mcp"
VITE_API_BASE_URL="http://localhost:$API_PORT" bun run build >"$work/build.log"

"$work/fakehetzner" -addr "127.0.0.1:$FAKE_PORT" >"$work/fake.log" 2>&1 & pids+=($!)
"$work/fakeovh" -addr "127.0.0.1:$OVH_PORT" >"$work/fakeovh.log" 2>&1 & pids+=($!)
mailpit --smtp "127.0.0.1:$SMTP_PORT" --listen "127.0.0.1:$MAILPIT_PORT" --smtp-auth-accept-any --smtp-auth-allow-insecure \
  >"$work/mailpit.log" 2>&1 & pids+=($!)
key() { openssl rand -hex 32; }
env -i PATH="$PATH" HOME="$HOME" SSL_CERT_FILE="$work/cert.pem" \
  HTTP_ADDR="127.0.0.1:$API_PORT" DATABASE_PATH="$work/serversnag.db" POLL_INTERVAL_SECONDS=1 \
  HCLOUD_TOKEN=fake HCLOUD_API_BASE_URL="http://127.0.0.1:$FAKE_PORT" \
  PROVIDERS=hetzner,ovh OVH_API_BASE_URL="http://127.0.0.1:$OVH_PORT" OVH_POLL_INTERVAL_SECONDS=1 \
  SITE_URL="http://localhost:$SITE_PORT" API_BASE_URL="http://localhost:$API_PORT" DEV_ALLOW_PRIVATE_TARGETS=true \
  SMTP_HOST=127.0.0.1 SMTP_PORT="$SMTP_PORT" SMTP_TLS_POLICY=opportunistic SMTP_USERNAME=e2e SMTP_PASSWORD=e2e \
  MAIL_FROM="ServerSnag <alerts@localhost.test>" \
  LEGAL_NAME="E2E Operator" POSTAL_ADDRESS="1 Test Street, Testville" \
  ALTCHA_HMAC_KEY="$(key)" TOKEN_HMAC_KEY="$(key)" \
  "$work/serversnag" server >"$work/api.log" 2>&1 & pids+=($!)
VITE_API_BASE_URL="http://localhost:$API_PORT" bunx vite preview --port "$SITE_PORT" --strictPort --host localhost \
  >"$work/preview.log" 2>&1 & pids+=($!)

for url in "http://127.0.0.1:$API_PORT/readyz" "http://127.0.0.1:$OVH_PORT/dedicated/server/datacenter/availabilities" "http://localhost:$SITE_PORT/" "http://127.0.0.1:$MAILPIT_PORT/api/v1/info"; do
  for _ in $(seq 100); do curl -fsS -o /dev/null "$url" && break; sleep 0.1; done
done

status=0
E2E_SITE_URL="http://localhost:$SITE_PORT" E2E_FAKE_HETZNER_URL="http://127.0.0.1:$FAKE_PORT" E2E_FAKE_OVH_URL="http://127.0.0.1:$OVH_PORT" \
  E2E_MAILPIT_URL="http://127.0.0.1:$MAILPIT_PORT" E2E_HOOK_PORT="$HOOK_PORT" \
  E2E_HOOK_CERT="$work/cert.pem" E2E_HOOK_KEY="$work/key.pem" \
  bunx playwright test "$@" || status=$?
if [ "$status" -ne 0 ]; then tail -n 40 "$work/api.log"; fi
exit "$status"
