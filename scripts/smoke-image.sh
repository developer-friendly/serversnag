#!/usr/bin/env bash
# Runs a built image and checks what makes it the all-in-one image: the site
# and the API on one port, JSON under /api/, and no operator in the pages.
#   scripts/smoke-image.sh <image>
set -euo pipefail

image=$1
port=18080
name=serversnag-smoke
# A throwaway secret for this run.
key=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')

docker rm -f "$name" >/dev/null 2>&1 || true
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
docker run -d --name "$name" -p "127.0.0.1:$port:8080" \
  -e SITE_URL="http://localhost:$port" -e API_BASE_URL="http://localhost:$port" \
  -e ALTCHA_HMAC_KEY="$key" -e TOKEN_HMAC_KEY="$key" -e HCLOUD_TOKEN=fake "$image" >/dev/null

for _ in $(seq 1 30); do
  curl -fsS -o /dev/null "http://localhost:$port/healthz" 2>/dev/null && break
  sleep 1
done

fail=0
check() { # path, status, content type prefix
  got=$(curl -s -o /dev/null -w '%{http_code} %{content_type}' "http://localhost:$port$1")
  case "$got" in "$2 $3"*) ;; *) echo "GET $1: got '$got', want '$2 $3'"; fail=1 ;; esac
}
check / 200 text/html
check /ovh/ 200 text/html
check /api/v1/meta 200 application/json
check /api/v1/nope 404 application/json
check /api/nope 404 application/json
check /nope/ 404 text/html
# Pages that name an operator or an origin are not in an image built without one.
check /privacy/ 404 text/html
check /sitemap.xml 404 text/html

if curl -s "http://localhost:$port/" | grep -qE 'serversnag\.com|phc_'; then
  echo "the home page names serversnag.com or carries an analytics key"
  fail=1
fi
[ "$fail" = 0 ] && echo "image ok"
exit "$fail"
