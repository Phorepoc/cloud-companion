#!/bin/sh
# Copyright The Phorepoc Authors
# SPDX-License-Identifier: AGPL-3.0-only
# Settings, Services through the real UI against a fake Portainer (internal/fakes/portainer, seeded) (Docker, repo root).
# Screenshots: web/test/out/services-*.png
set -eu
export FAKES='portainer open-webui'
# AI (docs/ai.md): Open WebUI as Cloud Companion reaches it and as phones are told; the board's Ollama (the fake's /ollama)
export PHECLOUD_AI_URL=http://open-webui:3000 PHECLOUD_AI_PUBLIC_URL=http://192.168.1.20:3000 PHECLOUD_AI_OLLAMA_URL=http://open-webui:3000/ollama
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"
DC="docker compose -p phesvc -f docker-compose.yml -f docker-compose.build.yml -f web/test/compose.passkey.yml -f web/test/compose.fakes.yml"
$DC down -v >/dev/null 2>&1 || true
sh web/test/pull.sh $DC
$DC up -d ${PHE_UP:---build} phecloud fakes > "$OUT/services-up.log" 2>&1 || { tail -20 "$OUT/services-up.log"; exit 1; }
trap '$DC down -v >/dev/null 2>&1' EXIT
A=$(docker exec phe-cloud-pk phecloud paircode --manage 2>/dev/null)
docker run --rm --name phe-playwright-svc --cpus 2 --memory 2g --network container:phe-cloud-pk --ipc=host \
    -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp -e BASE=http://localhost:8080 -e CODE="$A" -e OUT=/out \
    -e SERVER=http://portainer:9000 -e TOKEN=ptr_fake-portainer-token \
    mcr.microsoft.com/playwright:v1.49.1-noble sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning services.ts' \
    || { docker logs phe-cloud-pk 2>&1 | tail -10 | cut -c1-240; docker logs phe-fakes 2>&1 | tail -10 | cut -c1-240; exit 1; }
