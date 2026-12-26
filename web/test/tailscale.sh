#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Settings → Tailscale (tailscale.ts): Cloud Companion (phe-cloud:dev) with a real host manager beside it. The manager's docker is a
# stand-in that answers as Tailscale's command line does, from the files the test writes in /fake: no Tailscale, no account and no
# containers of its own (fake-docker). (Docker; repo root)
set -eu
export PHECLOUD_LINK_LISTS=off # nothing is fetched from outside
ROOT=$(pwd); OUT=$ROOT/web/test/out; mkdir -p "$OUT"; W=$(mktemp -d)
CODE=Q7XK-M3PD-T9RW-B2HF
trap 'docker rm -f -v phe-ts-cloud phe-ts-host >/dev/null 2>&1; docker volume rm phe-ts-sock >/dev/null 2>&1; docker run --rm -v "$W":/w alpine:3.22 rm -rf /w/state /w/fake; rm -rf "$W"' EXIT
[ -n "${PHE_UP:-}" ] || docker build -q -t phe-cloud:dev . >/dev/null
docker run --rm -v "$ROOT":/src -v "$W":/out -w /src -e CGO_ENABLED=0 -e GOFLAGS="-tags=goolm -buildvcs=false" \
  golang:1.26-bookworm@sha256:23ce71337b726608afb1bc00986e630a05034a87a87ea1fc2cd1ae5cf33387eb go build -o /out/phehost ./cmd/phehost
mkdir -p "$W/state" "$W/fake"; chmod 777 "$W/fake"
echo '{"features":{"core":{}}}' > "$W/state/state.json"
docker volume create phe-ts-sock >/dev/null
docker run -d --name phe-ts-host --hostname cloud-companion -v phe-ts-sock:/run/phehost -v "$W":/w -v "$W/fake":/fake -v "$ROOT/web/test/fake-docker":/usr/local/bin/docker:ro \
  -v "$ROOT/deploy/features":/features:ro debian:trixie-slim \
  /w/phehost -compose /w -features /features -state /w/state -socket /run/phehost/api.sock -listen 127.0.0.1:1 >/dev/null
docker run -d --name phe-ts-cloud -v phe-ts-sock:/run/phehost -e PHECLOUD_FIRST_OWNER_CODE=$CODE phe-cloud:dev >/dev/null
for _ in $(seq 1 60); do docker logs phe-ts-cloud 2>&1 | grep -q "web app listening" && break; sleep 1; done
docker run --rm --network container:phe-ts-cloud --ipc=host -v "$ROOT/web/test":/t -v "$OUT":/out -v "$W/fake":/fake -w /t -e HOME=/tmp \
  -e BASE=http://127.0.0.1:8080 -e OUT=/out -e CODE=$CODE -e SHOTS="${SHOTS:-}" mcr.microsoft.com/playwright:v1.49.1-noble \
  sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning tailscale.ts'
if docker logs phe-ts-host 2>&1 | grep -q tskey-; then echo "the auth key is in the manager's log"; exit 1; fi
echo "tailscale ok"
