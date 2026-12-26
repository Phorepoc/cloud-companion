#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Owner sign-in by user name and password (signin.ts): the first owner pairs with the first-owner code (as the board's setup page
# hands over), is offered a user name and password, sets up an authenticator app, then signs in with both. Cloud Companion
# (phe-cloud:dev) alone in its own container, no published ports. (Docker; repo root) Screenshots: web/test/out/signin-*.png
set -eu
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"
CODE=Q7XK-M3PD-T9RW-B2HF
trap 'docker rm -f -v phe-signin-cloud >/dev/null 2>&1' EXIT
[ -n "${PHE_UP:-}" ] || docker build -q -t phe-cloud:dev . >/dev/null
docker rm -f -v phe-signin-cloud >/dev/null 2>&1 || true
docker run -d --name phe-signin-cloud -e PHECLOUD_FIRST_OWNER_CODE=$CODE phe-cloud:dev >/dev/null
# the server is up once it answers (no fixed sleep)
for i in $(seq 1 60); do docker exec phe-signin-cloud phecloud paircode --manage >/dev/null 2>&1 && break; sleep 1; done
MANAGE=$(docker exec phe-signin-cloud phecloud paircode --manage 2>/dev/null)
docker run --rm --network container:phe-signin-cloud --ipc=host -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp \
  -e BASE=http://localhost:8080 -e OUT=/out -e CODE=$CODE -e MANAGE="$MANAGE" mcr.microsoft.com/playwright:v1.49.1-noble \
  sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning signin.ts' \
  || { echo '--- server log'; docker logs phe-signin-cloud 2>&1 | tail -12 | cut -c1-260; exit 1; }
