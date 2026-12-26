#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# A board's first boot with Tailscale added to it (setuptailscale.ts): the setup page of a real host manager, with a real Cloud
# Companion (phe-cloud:dev) and a real Caddy with the board's own certificate beside it, all in one network of their own. The
# manager's docker is a stand-in (fake-docker): no Tailscale and no account; a second Caddy stands in for the Tailscale address.
# The manager is started again when the test cuts its power. (Docker; repo root)
set -eu
export PHECLOUD_LINK_LISTS=off # nothing is fetched from outside
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"; W=$(mktemp -d)
trap 'docker rm -f -v phe-sts-host phe-sts-caddy phe-sts-tailnet phe-sts-cloud phe-sts-net >/dev/null 2>&1; docker volume rm phe-sts-sock >/dev/null 2>&1; docker run --rm -v "$W":/w alpine:3.22 rm -rf /w/state /w/fake /w/caddy; rm -rf "$W"' EXIT
[ -n "${PHE_UP:-}" ] || docker build -q -t phe-cloud:dev . >/dev/null
docker run --rm -v "$ROOT":/src -v "$W":/out -w /src -e CGO_ENABLED=0 -e GOFLAGS="-tags=goolm -buildvcs=false" \
  golang:1.26-bookworm@sha256:23ce71337b726608afb1bc00986e630a05034a87a87ea1fc2cd1ae5cf33387eb go build -o /out/phehost ./cmd/phehost
mkdir -p "$W/state" "$W/fake" "$W/caddy" "$W/tailnet"; NAME=cloud-companion.tail1234.ts.net; chmod 777 "$W/fake"
printf 'code=PINE-APPLE-42\n' > "$W/cloud-setup.txt"
docker volume create phe-sts-sock >/dev/null
docker run -d --name phe-sts-net --hostname cloud-companion --add-host phecloud:127.0.0.1 --add-host cloud-companion.local:127.0.0.1 \
  alpine:3.22 sleep infinity >/dev/null
# the board's own Caddyfile; port 80 is the manager's here as on a board, where Caddy's container has its port 80 to itself
sed 's/^{$/{\n\tauto_https disable_redirects/;' "$ROOT/deploy/Caddyfile.board" > "$W/Caddyfile"
docker run -d --name phe-sts-caddy --network container:phe-sts-net -e PHECLOUD_BOARD_IP=127.0.0.1 -v "$W/caddy":/data \
  -v "$W/Caddyfile":/etc/caddy/Caddyfile:ro caddy:2 >/dev/null
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 30 -subj "/CN=$NAME" -addext "subjectAltName=DNS:$NAME" \
  -keyout "$W/tailnet/key.pem" -out "$W/tailnet/cert.pem" 2>/dev/null
printf '{\n\tadmin off\n\tauto_https disable_redirects\n}\nhttps://%s:8444 {\n\ttls /t/cert.pem /t/key.pem\n\treverse_proxy phecloud:8080\n}\n' "$NAME" > "$W/tailnet/Caddyfile"
docker run -d --name phe-sts-tailnet --network container:phe-sts-net -v "$W/tailnet":/t:ro caddy:2 caddy run --config /t/Caddyfile >/dev/null
docker run -d --name phe-sts-host --network container:phe-sts-net -v phe-sts-sock:/run/phehost -v "$W":/w -v "$W/fake":/fake \
  -v "$ROOT/web/test/fake-docker":/usr/local/bin/docker:ro -v "$ROOT/deploy/features":/features:ro debian:trixie-slim \
  sh -c 'while :; do /w/phehost -compose /w -features /features -state /w/state -socket /run/phehost/api.sock -setup-code /w/cloud-setup.txt -hand-over 5s; sleep 1; done' >/dev/null
docker run --rm --network container:phe-sts-net --ipc=host -v "$ROOT/web/test":/t -v "$OUT":/out -v "$W/fake":/fake -w /t -e HOME=/tmp \
  -e OUT=/out -e SHOTS="${SHOTS:-}" mcr.microsoft.com/playwright:v1.49.1-noble \
  sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning setuptailscale.ts' &
P=$!
fail() { echo "$1"; docker logs --tail 20 phe-sts-host 2>&1; docker logs --tail 10 phe-sts-cloud 2>&1; exit 1; }
# the setup's own `compose up`: Cloud Companion starts with the first owner's code the manager made
i=0; until CODE=$(docker exec phe-sts-host sed -n 's/^PHECLOUD_FIRST_OWNER_CODE="\(.*\)"$/\1/p' /w/.env 2>/dev/null) && [ -n "$CODE" ]; do i=$((i + 1)); [ $i -lt 200 ] && kill -0 $P 2>/dev/null || fail "setup never started"; sleep 1; done
docker run -d --name phe-sts-cloud --network container:phe-sts-net -v phe-sts-sock:/run/phehost -e PHECLOUD_FIRST_OWNER_CODE="$CODE" \
  -e PHECLOUD_TRUSTED_PROXIES=127.0.0.0/8 phe-cloud:dev >/dev/null
i=0; until docker logs phe-sts-cloud 2>&1 | grep -q "web app listening"; do i=$((i + 1)); [ $i -lt 60 ] || fail "Cloud Companion didn't start"; sleep 1; done
# Caddy makes its root with the first certificate
docker exec phe-sts-net sh -c 'wget -q -O /dev/null --no-check-certificate https://cloud-companion.local/' || true
docker exec phe-sts-caddy cat /data/caddy/pki/authorities/local/root.crt > "$W/fake/root.crt"
touch "$W/fake/healthy"
wait $P || fail "the setup page failed"
if docker logs phe-sts-host 2>&1 | grep -q tskey-; then echo "the auth key is in the manager's log"; exit 1; fi
echo "setup with tailscale ok"
