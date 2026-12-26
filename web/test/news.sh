#!/bin/sh
# Copyright The Phorepoc Authors
# SPDX-License-Identifier: AGPL-3.0-only
# The pictures of stories and the daily summary in Feeds (docs/feeds.md) with a fake news site and a fake AI service (internal/fakes)
# (Docker, repo root): own compose project, fresh volume. Screenshots: web/test/out/news-*.png
set -eu
export FAKES="talk news"
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"
DC="docker compose -p phenews -f docker-compose.yml -f docker-compose.build.yml -f web/test/compose.passkey.yml -f web/test/compose.fakes.yml -f web/test/compose.news.yml"
$DC down -v >/dev/null 2>&1 || true
sh web/test/pull.sh $DC
# the browser has no way out of the network either: its packages are there before
docker run --rm -v "$ROOT/web/test":/t -w /t -e HOME=/tmp mcr.microsoft.com/playwright:v1.49.1-noble npm install --no-audit --no-fund --silent
$DC up -d ${PHE_UP:---build} phecloud fakes > "$OUT/news-up.log" 2>&1 || { tail -20 "$OUT/news-up.log"; exit 1; }
trap '$DC down -v >/dev/null 2>&1' EXIT
code() { docker exec phe-cloud-pk phecloud paircode "$@" 2>/dev/null; }
A=$(code --manage); P=$(code)
docker run --rm --name phe-playwright-news --cpus 2 --memory 2g --network container:phe-cloud-pk --ipc=host \
    -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp -e BASE=http://localhost:8080 -e CODES="$A,$P" -e OUT=/out -e AI=http://talk:3100 -e NEWS=http://news \
    mcr.microsoft.com/playwright:v1.49.1-noble node --experimental-strip-types --no-warnings=ExperimentalWarning news.ts \
    || { docker logs phe-cloud-pk 2>&1 | tail -10 | cut -c1-240; docker logs phe-fakes 2>&1 | tail -10 | cut -c1-240; exit 1; }
if docker logs phe-cloud-pk 2>&1 | grep -q 'sk-fake-talk-key\|harbour\|pics/'; then echo "news: the log has the key, or what is read"; exit 1; fi
