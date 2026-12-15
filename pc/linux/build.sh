#!/bin/sh
# Gera o app de computador para Linux, nativo em Go (sem Electron):
#   download/NataliaModas-Linux.deb     (Ubuntu, Mint, Debian, Pop!_OS...: instala com dois cliques ou "sudo apt install ./arquivo.deb")
#   download/NataliaModas-Linux.tar.xz  (qualquer Linux com a WebKitGTK 4.1)
# Precisa de: Go 1.24+, gcc, libwebkit2gtk-4.1-dev, dpkg-deb.
set -e
cd "$(dirname "$0")/.."
V=$(sed -n 's/^\tversao *= *"\(.*\)"/\1/p' main.go)
./preparar.sh
OUT=$(mktemp -d)
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o "$OUT/natalia-modas" .
mkdir -p ../download
# .deb
D="$OUT/deb"
mkdir -p "$D/DEBIAN" "$D/usr/bin" "$D/usr/share/applications" "$D/usr/share/icons/hicolor/512x512/apps"
cp "$OUT/natalia-modas" "$D/usr/bin/"
cp icone.png "$D/usr/share/icons/hicolor/512x512/apps/natalia-modas.png"
cat > "$D/usr/share/applications/natalia-modas.desktop" <<F
[Desktop Entry]
Type=Application
Name=Natália Modas
Comment=Vendas, estoque, clientes, caixa e nota fiscal
Exec=natalia-modas
Icon=natalia-modas
Terminal=false
Categories=Office;Finance;
StartupWMClass=natalia-modas
F
cat > "$D/DEBIAN/control" <<F
Package: natalia-modas
Version: $V
Architecture: amd64
Maintainer: Natália Modas
Depends: libwebkit2gtk-4.1-0, libc6 (>= 2.34)
Section: misc
Priority: optional
Description: Natália Modas: vendas, estoque, clientes, caixa e nota fiscal
 O mesmo app do celular, para o computador, com nota fiscal (NFC-e e NF-e)
 e sincronização pela nuvem.
F
chmod 755 "$D/usr/bin/natalia-modas"
dpkg-deb --root-owner-group -Zxz --build "$D" ../download/NataliaModas-Linux.deb >/dev/null
# .tar.xz
T="$OUT/NataliaModas"
mkdir -p "$T"
cp "$OUT/natalia-modas" "$T/NataliaModas"
cp icone.png "$T/icone.png"
cp linux/instalar.sh "$T/instalar.sh"
chmod +x "$T/NataliaModas" "$T/instalar.sh"
(cd "$OUT" && tar -cf - NataliaModas | xz -9 > NataliaModas-Linux.tar.xz)
mv "$OUT/NataliaModas-Linux.tar.xz" ../download/
rm -rf "$OUT"
echo "Linux: download/NataliaModas-Linux.deb e download/NataliaModas-Linux.tar.xz"
