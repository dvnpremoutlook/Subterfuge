#!/usr/bin/env sh
# Lists the icons in static/art (static/art/manifest.json) so the UI only
# requests icons that exist. Run from ui/; bun run dev and build run it.
set -e
cd "$(dirname "$0")/../static/art"
find . -name '*.svg' | sed 's|^\./||; s|\.svg$||' | sort | awk 'BEGIN{printf "["} {printf "%s\"%s\"", (NR>1?",":""), $0} END{print "]"}' > manifest.json
echo "art manifest: $(grep -o '"' manifest.json | wc -l | awk '{print $1/2}') icons"
