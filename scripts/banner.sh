#!/usr/bin/env bash
# Renders docs/assets/banner.html at 1280x640, into banner.png in English and
# banner.es.png in Spanish. It needs Chrome or Chromium, and the network for the
# fonts.
#
#   CHROME=/path/to/chrome scripts/banner.sh
set -euo pipefail

assets="$(cd "$(dirname "$0")/../docs/assets" && pwd)"

chrome="${CHROME:-}"
for candidate in google-chrome chromium "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"; do
	[ -n "$chrome" ] || chrome="$(command -v "$candidate" || true)"
done
if [ -z "$chrome" ]; then
	echo "banner: Chrome not found: set CHROME to its path" >&2
	exit 1
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# render LANGUAGE FILE
render() {
	"$chrome" --headless=new --disable-gpu --no-first-run --user-data-dir="$work/profile" \
		--hide-scrollbars --force-device-scale-factor=1 --window-size=1280,640 \
		--virtual-time-budget=10000 --enable-logging=stderr \
		--screenshot="$work/$2" "file://$assets/banner.html#$1" 2>"$work/log" || {
		cat "$work/log" >&2
		echo "banner: Chrome failed" >&2
		exit 1
	}

	# The page says whether its fonts loaded. Without them the text would come
	# out in another font, and the picture would still look finished.
	if ! grep -q "banner: ready" "$work/log"; then
		grep "banner: " "$work/log" >&2 || cat "$work/log" >&2
		echo "banner: not rendered: the fonts didn't load" >&2
		exit 1
	fi
}

render en banner.png
render es banner.es.png
mv "$work/banner.png" "$work/banner.es.png" "$assets/"
echo "$assets/banner.png"
echo "$assets/banner.es.png"
