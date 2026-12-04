#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Docs are for the people who use and run Cloud Companion. This fails on what belongs elsewhere (test notes, dates,
# measurements, plans, history) and on images that are missing. A line can opt out with <!-- docs-check: allow -->.
cd "$(dirname "$0")/.." || exit 1
files=${*:-$(ls README.md SECURITY.md docs/*.md client/*.md client/*/README.md android/README.md web/STYLE.md 2>/dev/null)}
bad='\b20[0-9]{2}-[01][0-9]-[0-3][0-9]\b|verified by|tested (on|with|by)|test (run|server|machine|phone)|measured|measurements|benchmark|round [0-9]|not done|not yet|for now|for the moment|from memory|\bTODO\b|\bFIXME\b|\bXXX\b|we decided|decided to|the user (asked|wanted|said|tested|found)|owner (asked|wanted|said)|\breplacing\b|\bused to\b|\bpreviously\b|no longer|\bClaude\b|\bLLM\b'
fail=0
for f in $files; do
  # outside code blocks only
  out=$(awk '/^```/{c=!c; next} !c {printf "%d:%s\n", FNR, $0}' "$f" | grep -iE "$bad" | grep -v 'docs-check: allow' | sed "s|^|$f:|")
  [ -n "$out" ] && { echo "$out"; fail=1; }
  for img in $(grep -oE '(src="|\]\()[^")#]+\.(png|jpe?g|gif|svg|webp)' "$f" | sed -E 's/^(src="|\]\()//'); do
    case $img in http*) continue;; esac
    [ -e "$(dirname "$f")/$img" ] || { echo "$f: missing image $img"; fail=1; }
  done
done
[ $fail = 0 ] || echo "check-docs: docs describe the product as it is now, for its users. See CONTRIBUTING.md, Writing docs."
exit $fail
