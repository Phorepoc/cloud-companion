#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# The web app's connection to its server (Docker, repo root): own compose project (pheconn). connection.ts: the saved copy
# of the app opens while the server is away and connects by itself when it is back; a connection that has gone dead is
# noticed and made again; one that is only slow to be heard (a page that was not running) is not cut.
set -eu
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"
DC="docker compose -p pheconn -f docker-compose.yml -f docker-compose.build.yml -f web/test/compose.passkey.yml"
$DC down -v >/dev/null 2>&1 || true
sh web/test/pull.sh $DC
$DC up -d ${PHE_UP:---build} phecloud > "$OUT/connection-up.log" 2>&1 || { tail -20 "$OUT/connection-up.log"; exit 1; }
trap '$DC down -v >/dev/null 2>&1' EXIT
sleep 4
A=$(docker exec phe-cloud-pk phecloud paircode --manage 2>/dev/null)
NET=$(docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{end}}' phe-cloud-pk)
# on the stack's network, not in the server's own: the test reaches the server through a relay of its own on localhost (a
# secure address, so the service worker is there), which it takes away and puts back as a server that stops and starts
docker run --rm --name phe-playwright-conn --cpus 2 --memory 2g --network "$NET" --ipc=host \
    -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp -e UPSTREAM=phecloud:8080 -e CODE="$A" -e OUT=/out \
    mcr.microsoft.com/playwright:v1.49.1-noble sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning connection.ts' \
    || { docker logs phe-cloud-pk 2>&1 | tail -8 | cut -c1-240; exit 1; }
echo "CONNECTION PASS"
