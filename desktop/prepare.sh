#!/bin/sh
# Copies the web app and icon into bundle/, which is embedded so the program ships as a single file.
set -e
cd "$(dirname "$0")"
rm -rf bundle && mkdir -p bundle/web
for f in index.html fiscal.js sefaz.js config.js sync.js icon.svg; do cp "../web/$f" bundle/web/; done
cp -r ../web/fonts ../web/lib bundle/web/
cp icon.png bundle/
