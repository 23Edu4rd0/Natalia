#!/bin/sh
# Gera download/NataliaModas-Windows.exe (instalador), nativo em Go (sem Electron), compilado daqui do Linux.
# Usa o WebView2 que já vem no Windows 10 e 11. Precisa de: Go 1.24+, mingw-w64, makensis (pacote nsis).
set -e
cd "$(dirname "$0")/.."
V=$(sed -n 's/^\tversao *= *"\(.*\)"/\1/p' main.go)
./preparar.sh
sed "s/@V@/$V/g; s/@VV@/$(echo "$V" | tr . ,),0,0/g" windows/app.rc > windows/app.gerado.rc
x86_64-w64-mingw32-windres -I windows windows/app.gerado.rc -O coff -o rsrc_windows_amd64.syso
OUT=$(mktemp -d)
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++ \
  go build -trimpath -ldflags "-s -w -H windowsgui" -o "$OUT/NataliaModas.exe" .
rm -f rsrc_windows_amd64.syso windows/app.gerado.rc
mkdir -p ../download
makensis -V2 -DEXE="$OUT/NataliaModas.exe" -DICONE="$(pwd)/icone.ico" -DVERSAO="$V.0" \
  -DSAIDA="$(cd ../download && pwd)/NataliaModas-Windows.exe" windows/instalador.nsi
rm -rf "$OUT"
echo "Windows: download/NataliaModas-Windows.exe"
