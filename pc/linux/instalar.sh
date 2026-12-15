#!/bin/sh
# Põe a Natália Modas no menu de aplicativos (só para o seu usuário) e abre o programa.
# Rode de dentro da pasta extraída: ./instalar.sh
set -e
P="$(cd "$(dirname "$0")" && pwd)"
if ! ldconfig -p 2>/dev/null | grep -q 'libwebkit2gtk-4.1\.so'; then
  echo "Falta a biblioteca WebKitGTK 4.1, que o programa usa para mostrar as telas."
  echo "  Ubuntu, Mint, Debian, Pop!_OS:  sudo apt install libwebkit2gtk-4.1-0"
  echo "  Fedora:                          sudo dnf install webkit2gtk4.1"
  echo "  Arch, Manjaro:                   sudo pacman -S webkit2gtk-4.1"
  exit 1
fi
mkdir -p "$HOME/.local/share/applications" "$HOME/.local/share/icons/hicolor/512x512/apps"
cp "$P/icone.png" "$HOME/.local/share/icons/hicolor/512x512/apps/natalia-modas.png"
E=$(printf '%s' "$P/NataliaModas" | sed 's/[\\"`$]/\\&/g')
cat > "$HOME/.local/share/applications/natalia-modas.desktop" <<F
[Desktop Entry]
Type=Application
Name=Natália Modas
Comment=Vendas, estoque, clientes, caixa e nota fiscal
Exec="$E"
Icon=natalia-modas
Terminal=false
Categories=Office;Finance;
StartupWMClass=natalia-modas
F
command -v update-desktop-database >/dev/null && update-desktop-database "$HOME/.local/share/applications" 2>/dev/null || true
echo "Pronto: a Natália Modas está no menu de aplicativos."
nohup "$P/NataliaModas" >/dev/null 2>&1 &
