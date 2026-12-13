#!/bin/sh
# Gera download/NataliaModas-Windows.exe (instalador). Precisa de: unzip, npm, makensis (pacote nsis).
# Para não baixar o Electron de novo: ELECTRON_ZIP=/caminho/electron-v45.4.1-win32-x64.zip ./build.sh
set -e
cd "$(dirname "$0")"
V=45.4.1
OUT=$(mktemp -d)
if [ -n "$ELECTRON_ZIP" ]; then cp "$ELECTRON_ZIP" "$OUT/e.zip"
else curl -sSLf -o "$OUT/e.zip" "https://github.com/electron/electron/releases/download/v$V/electron-v$V-win32-x64.zip"; fi
A="$OUT/NataliaModas"
mkdir -p "$A" && (cd "$A" && unzip -q ../e.zip)
find "$A/locales" -type f ! -name pt-BR.pak ! -name en-US.pak -delete
rm -f "$A/LICENSES.chromium.html" "$A/resources/default_app.asar"
# compilador de shaders do DirectX: só serve para WebGPU, que o app não usa (26 MB a menos)
rm -f "$A/dxcompiler.dll" "$A/dxil.dll"
../montar-app.sh "$A/resources/app"
# ícone e nome no .exe (sem precisar do Windows)
(cd "$OUT" && npm install --silent --no-audit --no-fund --no-package-lock resedit-cli@2.0.0 >/dev/null 2>&1)
"$OUT/node_modules/.bin/resedit" --in "$A/electron.exe" --out "$A/NataliaModas.exe" \
  --icon 1,../icone.ico --product-name "Natália Modas" --file-description "Natália Modas" \
  --company-name "Natália Modas" --original-filename NataliaModas.exe --internal-name NataliaModas \
  --file-version 8.0.0.0 --product-version 8.0.0.0 --lang 1033
rm "$A/electron.exe"
mkdir -p ../../download
makensis -V2 -DAPP="$A" -DSAIDA="$(cd ../../download && pwd)/NataliaModas-Windows.exe" instalador.nsi
rm -rf "$OUT"
echo "Windows: download/NataliaModas-Windows.exe"
