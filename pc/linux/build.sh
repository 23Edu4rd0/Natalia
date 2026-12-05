#!/bin/sh
# Gera download/NataliaModas-Linux.tar.xz (Electron com o mesmo app web).
set -e
cd "$(dirname "$0")"
V=45.4.1
OUT=$(mktemp -d)
curl -sSLf -o "$OUT/e.zip" "https://github.com/electron/electron/releases/download/v$V/electron-v$V-linux-x64.zip"
mkdir -p "$OUT/NataliaModas" && cd "$OUT/NataliaModas" && unzip -q ../e.zip && cd - >/dev/null
A="$OUT/NataliaModas"
mv "$A/electron" "$A/natalia-modas"
find "$A/locales" -type f ! -name pt-BR.pak ! -name en-US.pak -delete
rm -f "$A/LICENSES.chromium.html" "$A/resources/default_app.asar"
mkdir -p "$A/resources/app/web"
cp main.js preload.js package.json icone.png "$A/resources/app/"
cp -r ../../web/index.html ../../web/manifest.webmanifest ../../web/icon.svg ../../web/*.png ../../web/fonts ../../web/lib "$A/resources/app/web/"
printf '#!/bin/sh\n# Se aparecer erro de "sandbox", rode: ./abrir.sh --no-sandbox\ncd "$(dirname "$0")" && exec ./natalia-modas "$@"\n' > "$A/abrir.sh" && chmod +x "$A/abrir.sh"
(cd "$OUT" && tar -cf - NataliaModas | xz -9 -T0 > NataliaModas-Linux.tar.xz)
mv "$OUT/NataliaModas-Linux.tar.xz" ../../download/ && rm -rf "$OUT"
echo "Linux: download/NataliaModas-Linux.tar.xz"
