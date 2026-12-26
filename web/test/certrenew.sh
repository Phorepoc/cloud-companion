#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# The board's own certificate (Docker, repo root): own compose project (phecert).
#   1. Caddy as a board ran it before (12 hour certificates), then with deploy/Caddyfile.board on the same volume, as after an
#      update: the root is the same, a certificate lasts over two years and under 825 days, and a restart and a new container
#      serve the same one.
#   2. A browser that was told to accept the certificate, a renewal, and Caddy starting again (certrenew.ts): Firefox with a
#      real exception, Chromium accepting the one certificate there was. The app says why it is not connected and "Try again"
#      leads to the browser's own certificate warning.
set -eu
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"
DC="docker compose -p phecert -f docker-compose.yml -f docker-compose.build.yml -f web/test/compose.passkey.yml -f web/test/compose.certrenew.yml"
CLOUD=phe-cloud-pk; CADDY=phe-caddy; RENEW=phe-caddy-renew
$DC --profile tls down -v >/dev/null 2>&1 || true
sh web/test/pull.sh $DC --profile tls
cat > "$OUT/Caddyfile.before" <<'EOC'
{
	default_sni {$PHECLOUD_BOARD_IP}
	skip_install_trust
}
https:// {
	tls internal {
		on_demand
	}
	reverse_proxy phecloud:8080
}
EOC
CADDYFILE="$OUT/Caddyfile.before" $DC --profile tls up -d ${PHE_UP:---build} phecloud caddy renew > "$OUT/certrenew-up.log" 2>&1 || { tail -20 "$OUT/certrenew-up.log"; exit 1; }
trap '$DC --profile tls down -v >/dev/null 2>&1; rm -f "$OUT"/certrenew-flag-*' EXIT
NET=$(docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{end}}' "$CLOUD")
pw() { # pw <name> <env...>: certrenew.ts in the Playwright image, on the stack's network
    n=$1; shift
    docker run --rm --name "phe-playwright-cert-$n" --cpus 2 --memory 2g --network "$NET" --ipc=host \
        -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp -e OUT=/out "$@" \
        mcr.microsoft.com/playwright:v1.49.1-noble sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning certrenew.ts'
}
sleep 4
pw before -e PHASE=before
ROOTCRT=/data/caddy/pki/authorities/local/root.crt
docker exec "$CADDY" cat $ROOTCRT > "$OUT/certrenew-root.crt"
before=$(docker inspect -f '{{.Id}}' "$CADDY")
export CADDYFILE=./deploy/Caddyfile.board
$DC --profile tls up -d --no-build caddy >> "$OUT/certrenew-up.log" 2>&1   # the update: the new Caddyfile, the same volume
[ "$(docker inspect -f '{{.Id}}' "$CADDY")" != "$before" ] || { echo "Caddy was not started again with its new file"; exit 1; }
sleep 3
docker exec "$CADDY" cat $ROOTCRT | cmp -s - "$OUT/certrenew-root.crt" || { echo "the update replaced the root certificate people have installed"; exit 1; }
pw after -e PHASE=after
docker restart "$CADDY" >/dev/null; sleep 3
pw restarted -e PHASE=kept
$DC --profile tls up -d --no-build --force-recreate caddy >> "$OUT/certrenew-up.log" 2>&1; sleep 3
pw recreated -e PHASE=kept

for b in firefox chromium; do
    rm -f "$OUT"/certrenew-flag-*
    A=$(docker exec "$CLOUD" phecloud paircode --manage 2>/dev/null)
    # Caddy starts again when the browser has seen the renewal: what the browser remembered of the old connection is then gone
    ( i=0; while [ $i -lt 400 ] && [ ! -f "$OUT/certrenew-flag-need" ]; do sleep 0.5; i=$((i + 1)); done
      [ -f "$OUT/certrenew-flag-need" ] && docker restart "$RENEW" >/dev/null && touch "$OUT/certrenew-flag-done" ) &
    pw "$b" -e PHASE=renewal -e BROWSER=$b -e CODE="$A" || { docker logs "$CLOUD" 2>&1 | tail -8 | cut -c1-240; exit 1; }
    wait
done
echo "CERTRENEW PASS"
