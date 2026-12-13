#!/bin/sh
# Monta a pasta resources/app do programa de computador (igual no Linux e no Windows).
# Uso: ./montar-app.sh <pasta resources/app>
set -e
cd "$(dirname "$0")"
R="$1"
mkdir -p "$R/web" "$R/icp"
cp main.js preload.js fiscal-pc.js package.json icone.png icone.ico "$R/"
cp -r ../web/index.html ../web/fiscal.js ../web/sefaz.js ../web/nuvem.js ../web/nuvem-config.js ../web/icon.svg ../web/fonts ../web/lib "$R/web/"
cp ../android/icp/*.crt "$R/icp/"
(cd "$R" && npm install --omit=dev --no-package-lock --no-audit --no-fund --silent)
