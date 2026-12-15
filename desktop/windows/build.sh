#!/bin/sh
# Cross-builds download/NataliaModas-Windows.exe (installer) from Linux. Uses the WebView2 runtime shipped with Windows 10/11.
# Needs: Go 1.24+, mingw-w64, makensis (nsis).
set -e
cd "$(dirname "$0")/.."
V=$(sed -n 's/^\tversion *= *"\(.*\)"/\1/p' main.go)
./prepare.sh
sed "s/@V@/$V/g; s/@VV@/$(echo "$V" | tr . ,),0,0/g" windows/app.rc > windows/app.generated.rc
x86_64-w64-mingw32-windres -I windows windows/app.generated.rc -O coff -o rsrc_windows_amd64.syso
OUT=$(mktemp -d)
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc CXX=x86_64-w64-mingw32-g++ \
  go build -trimpath -ldflags "-s -w -H windowsgui" -o "$OUT/NataliaModas.exe" .
rm -f rsrc_windows_amd64.syso windows/app.generated.rc
mkdir -p ../download
makensis -V2 -DEXE="$OUT/NataliaModas.exe" -DICON="$(pwd)/icon.ico" -DVERSION="$V.0" \
  -DOUTPUT="$(cd ../download && pwd)/NataliaModas-Windows.exe" windows/installer.nsi
rm -rf "$OUT"
echo "Windows: download/NataliaModas-Windows.exe"
