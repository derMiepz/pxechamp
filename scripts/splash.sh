#!/bin/sh
# Draws splash/*.png: the built-in pictures behind the boot menu from splash/splash.svg (the
# friends of Weeb: splash/weeb.svg, the cats: web/src/lib/cats), the card of the QR code from splash/card.svg, and Pixie from splash/pixie.svg and splash/stars.svg.
# Needs chromium, ImageMagick and web/node_modules (the font). Commit the pictures.

set -e
cd "$(dirname "$0")/../splash"
for name in Midnight Champ Network Weeb Cats; do
	chromium --headless --allow-file-access-from-files --hide-scrollbars --window-size=1024,768 \
		--screenshot="$PWD/$name.png" "file://$PWD/splash.svg#$name"
	convert "$name.png" -strip -define png:color-type=2 -define png:compression-level=9 "$name.png"
done
convert Cats.png +dither -colors 256 -define png:compression-level=9 PNG8:Cats.png # a quarter of the size, looks the same
for pic in card:185,210 pixie:290,285 stars:230,185; do
	name=${pic%:*}
	chromium --headless --allow-file-access-from-files --hide-scrollbars --default-background-color=00000000 \
		--window-size="${pic#*:}" --screenshot="$PWD/$name.png" "file://$PWD/$name.svg"
	convert "$name.png" -strip -define png:compression-level=9 "$name.png"
done
ls -l *.png
