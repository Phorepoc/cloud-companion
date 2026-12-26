#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Screenshots for docs/, with demo data only (Docker, repo root): its own compose project, fresh volumes, the released image.
# Writes docs/images/*.png.
set -eu
ROOT=$(pwd); OUT=${DOCS_OUT:-$ROOT/docs/images}; mkdir -p "$OUT"
export PHECLOUD_VERSION=${PHECLOUD_VERSION:-latest}
# PHE_BUILD=1 builds the image from this checkout (needs GITHUB_PACKAGES_TOKEN) instead of pulling the release
DC="docker compose -p phedocshots -f docker-compose.yml ${PHE_BUILD:+-f docker-compose.build.yml} -f web/test/compose.passkey.yml"
$DC down -v >/dev/null 2>&1 || true
$DC up -d ${PHE_BUILD:+--build} phecloud >/dev/null
trap '$DC down -v >/dev/null 2>&1' EXIT
sleep 8
# demo files for the Files page
docker run --rm --volumes-from phe-cloud-pk alpine:3.20 sh -c 'd=/data/files; mkdir -p "$d/Documents" "$d/Music" "$d/Pictures/Holiday"; for f in Documents/Budget.ods Documents/Recipes.pdf Documents/Notes.txt Music/Playlist.m3u; do echo demo > "$d/$f"; done; chown -R $(stat -c %u:%g /data) "$d"'
A=$(docker exec phe-cloud-pk phecloud paircode --manage 2>/dev/null | head -1); P=$(docker exec phe-cloud-pk phecloud paircode 2>/dev/null | head -1)
docker run --rm --name phe-playwright-docs --user "$(id -u):$(id -g)" --cpus 2 --memory 2g --network container:phe-cloud-pk --ipc=host \
  -v "$ROOT/web/test":/t -v "$OUT":/out -w /t -e HOME=/tmp -e BASE=http://localhost:8080 -e CODES="$A,$P" -e OUT=/out -e DOCS_TS="${DOCS_TS:-docs-shots.ts}" \
  mcr.microsoft.com/playwright:v1.49.1-noble sh -c 'npm install --no-audit --no-fund --silent && node --experimental-strip-types --no-warnings=ExperimentalWarning ${DOCS_TS:-docs-shots.ts}'
# trim the empty space under the content (rows the colour of the bottom edge), keeping a margin
python3 - "$OUT" <<'PY'
import sys, glob
from PIL import Image
for f in glob.glob(sys.argv[1] + '/*.png'):
    im = Image.open(f).convert('RGB'); w, h = im.size; px = im.load(); bg = px[w - 1, h - 1]
    y = h - 1
    while y > 0 and all(sum(abs(a - b) for a, b in zip(px[x, y], bg)) < 24 for x in range(0, w, 4)): y -= 1
    if y < h - 41: im.crop((0, 0, w, y + 40)).save(f)
PY
