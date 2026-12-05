#!/bin/sh
# Gera download/NataliaModas-Windows.zip (app de PC para Windows 10/11, usa o Edge WebView2 do sistema).
# Precisa do .NET SDK 8 (compila para .NET Framework 4.8, que já vem no Windows).
set -e
cd "$(dirname "$0")"
OUT=$(mktemp -d)
dotnet build -c Release -o "$OUT/bin" -nologo
mkdir -p "$OUT/pkg/Natalia Modas"
cp -r "$OUT/bin/NataliaModas.exe" "$OUT/bin/NataliaModas.exe.config" "$OUT/bin/Microsoft.Web.WebView2.Core.dll" \
      "$OUT/bin/Microsoft.Web.WebView2.WinForms.dll" "$OUT/bin/runtimes" "$OUT/bin/web" LEIA-ME.txt "$OUT/pkg/Natalia Modas/"
rm -f ../../download/NataliaModas-Windows.zip
(cd "$OUT/pkg" && zip -qr9 "$OLDPWD/../../download/NataliaModas-Windows.zip" "Natalia Modas")
rm -rf "$OUT" bin obj
echo "Windows: download/NataliaModas-Windows.zip"
