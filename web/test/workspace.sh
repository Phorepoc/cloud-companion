#!/bin/sh
# Copyright The Phorepoc Authors
# SPDX-License-Identifier: AGPL-3.0-only
# The AI workspace on the desktop (docs/agents.md) with a fake AI service (internal/fakes/talk), the fake hub for the calendar and mail,
# and a fake IRC network (Docker, repo root): own compose project, fresh volume. Screenshots: web/test/out/workspace-*.png
set -eu
export FAKES="talk hub irc"
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"
DC="docker compose -p phews -f docker-compose.yml -f docker-compose.build.yml -f web/test/compose.passkey.yml -f web/test/compose.fakes.yml -f web/test/compose.mailfiles.yml"
$DC down -v >/dev/null 2>&1 || true
sh web/test/pull.sh $DC
$DC up -d ${PHE_UP:---build} phecloud fakes > "$OUT/workspace-up.log" 2>&1 || { tail -20 "$OUT/workspace-up.log"; exit 1; }
trap '$DC down -v >/dev/null 2>&1' EXIT
code() { docker exec phe-cloud-pk phecloud paircode "$@" 2>/dev/null; }
A=$(code --manage); P=$(code)
docker run --rm --name phe-playwright-ws --cpus 2 --memory 2g --network container:phe-cloud-pk --ipc=host \
    -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp -e BASE=http://localhost:8080 -e CODES="$A,$P" -e OUT=/out -e AI=http://talk:3100 -e IRC=irc -e BROWSER="${BROWSER:-chromium}" \
    mcr.microsoft.com/playwright:v1.49.1-noble sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning workspace.ts' \
    || { docker logs phe-cloud-pk 2>&1 | tail -10 | cut -c1-240; docker logs phe-fakes 2>&1 | tail -10 | cut -c1-240; exit 1; }
# what was put in and said, and the service's key, are nowhere in the server's log
if docker logs phe-cloud-pk 2>&1 | grep -q 'sk-fake-talk-key\|Dentist\|Lunch\|Porto'; then echo "workspace: the log has words of the workspace, or the key"; exit 1; fi
