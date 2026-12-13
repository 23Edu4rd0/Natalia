#!/bin/sh
# Gera download/NataliaModas-Linux.tar.xz: Electron com o mesmo app do celular (nota fiscal e nuvem incluídas).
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
../montar-app.sh "$A/resources/app"
cp abrir.sh "$A/abrir.sh" && chmod +x "$A/abrir.sh"
(cd "$OUT" && tar -cf - NataliaModas | xz -9 -T0 > NataliaModas-Linux.tar.xz)
mkdir -p ../../download && mv "$OUT/NataliaModas-Linux.tar.xz" ../../download/ && rm -rf "$OUT"
echo "Linux: download/NataliaModas-Linux.tar.xz"
