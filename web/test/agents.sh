#!/bin/sh
# Copyright The Phorepoc Authors
# SPDX-License-Identifier: AGPL-3.0-only
# Agents (docs/agents.md) through the real UI with a fake AI service whose answers the suite writes (internal/fakes/talk) (Docker, repo
# root): own compose project, fresh volume. Screenshots: web/test/out/agents-*.png
set -eu
export FAKES=talk
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"
DC="docker compose -p pheagents -f docker-compose.yml -f docker-compose.build.yml -f web/test/compose.passkey.yml -f web/test/compose.fakes.yml"
$DC down -v >/dev/null 2>&1 || true
sh web/test/pull.sh $DC
$DC up -d ${PHE_UP:---build} phecloud fakes > "$OUT/agents-up.log" 2>&1 || { tail -20 "$OUT/agents-up.log"; exit 1; }
trap '$DC down -v >/dev/null 2>&1' EXIT
code() { docker exec phe-cloud-pk phecloud paircode "$@" 2>/dev/null; }
A=$(code --manage); B=$(code --manage); P=$(code)
docker run --rm --name phe-playwright-agents --cpus 2 --memory 2g --network container:phe-cloud-pk --ipc=host \
    -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp -e BASE=http://localhost:8080 -e CODES="$A,$B,$P" -e OUT=/out -e AI=http://talk:3100 \
    mcr.microsoft.com/playwright:v1.49.1-noble sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning agents.ts' \
    || { docker logs phe-cloud-pk 2>&1 | tail -10 | cut -c1-240; docker logs phe-fakes 2>&1 | tail -10 | cut -c1-240; exit 1; }
# what was said, and the service's key, are nowhere in the server's log
if docker logs phe-cloud-pk 2>&1 | grep -q 'sk-fake-talk-key\|Porto\|You said'; then echo "agents: the log has words of a conversation, or the key"; exit 1; fi
