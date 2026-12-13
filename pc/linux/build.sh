#!/bin/sh
# Gera download/NataliaModas-Linux.tar.xz: Electron com o mesmo app do celular (nota fiscal incluída).
# Para não baixar o Electron de novo: ELECTRON_ZIP=/caminho/electron-v45.4.1-linux-x64.zip ./build.sh
set -e
cd "$(dirname "$0")"
V=45.4.1
OUT=$(mktemp -d)
if [ -n "$ELECTRON_ZIP" ]; then cp "$ELECTRON_ZIP" "$OUT/e.zip"
else curl -sSLf -o "$OUT/e.zip" "https://github.com/electron/electron/releases/download/v$V/electron-v$V-linux-x64.zip"; fi
mkdir -p "$OUT/NataliaModas" && (cd "$OUT/NataliaModas" && unzip -q ../e.zip)
A="$OUT/NataliaModas"
mv "$A/electron" "$A/natalia-modas"
find "$A/locales" -type f ! -name pt-BR.pak ! -name en-US.pak -delete
rm -f "$A/LICENSES.chromium.html" "$A/resources/default_app.asar"
R="$A/resources/app"
mkdir -p "$R/web" "$R/icp"
cp main.js preload.js fiscal-pc.js package.json icone.png "$R/"
cp -r ../../web/index.html ../../web/fiscal.js ../../web/sefaz.js ../../web/icon.svg ../../web/fonts ../../web/lib "$R/web/"
cp ../../android/icp/*.crt "$R/icp/"
(cd "$R" && npm install --omit=dev --no-package-lock --no-audit --no-fund --silent)
printf '#!/bin/sh\n# Se aparecer erro de "sandbox", rode: ./abrir.sh --no-sandbox\ncd "$(dirname "$0")" && exec ./natalia-modas "$@"\n' > "$A/abrir.sh" && chmod +x "$A/abrir.sh"
(cd "$OUT" && tar -cf - NataliaModas | xz -9 -T0 > NataliaModas-Linux.tar.xz)
mkdir -p ../../download && mv "$OUT/NataliaModas-Linux.tar.xz" ../../download/ && rm -rf "$OUT"
echo "Linux: download/NataliaModas-Linux.tar.xz"
