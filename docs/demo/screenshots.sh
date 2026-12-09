#!/usr/bin/env bash
# Renders the README screenshots from docs/demo/index.html (made-up data).
# Needs the Vite dev server: run `bun run dev:web` (or `bun run dev`) first.
set -euo pipefail

cd "$(dirname "$0")/../.."
CHROME="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
BASE="${BASE:-http://localhost:5173/docs/demo/index.html}"
OUT=docs/screenshots
PROFILE="$(mktemp -d)"
trap 'rm -rf "$PROFILE"' EXIT
mkdir -p "$OUT"

shot() {
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars --no-first-run \
    --user-data-dir="$PROFILE" --window-size=1300,880 --force-device-scale-factor=2 \
    --default-background-color=00000000 --virtual-time-budget=4000 \
    --screenshot="$PWD/$OUT/$1.png" "$BASE$2" 2>/dev/null
  echo "$OUT/$1.png"
}

shot light ""
shot dark "?dark&view=Reading"
shot compose "?compose"
shot tags "?editor&dark"
