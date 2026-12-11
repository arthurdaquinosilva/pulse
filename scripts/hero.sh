#!/bin/sh
# Render docs/hero.png (2x) from docs/overview.svg with headless Chrome.
set -e
cd "$(dirname "$0")/.."
CHROME="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
[ -x "$CHROME" ] || { echo "hero: set CHROME to a Chrome/Chromium binary" >&2; exit 1; }
PROFILE="$(mktemp -d)"
trap 'rm -rf "$PROFILE"' EXIT
"$CHROME" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=2 \
  --user-data-dir="$PROFILE" --window-size=1360,1200 \
  --screenshot="$PWD/docs/hero.png" "file://$PWD/scripts/hero.html" >/dev/null 2>&1
# Headless Chrome's viewport is shorter than its window, and it pads the
# screenshot with junk: render tall, then crop to the 1360x1000 page (2x).
go run scripts/crop.go docs/hero.png 2720 2000
echo "wrote docs/hero.png"
