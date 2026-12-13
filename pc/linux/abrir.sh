#!/bin/sh
# Abre a Natália Modas. Na primeira vez, também coloca o ícone no menu de aplicativos.
D=$(cd "$(dirname "$0")" && pwd)
# Ubuntu 24.04+ e Mint 22+ bloqueiam a "sandbox" do Chromium em programas fora da loja: aí abre sem ela.
EXTRA=""
if [ "$(stat -c %u:%a "$D/chrome-sandbox" 2>/dev/null)" != "0:4755" ]; then
  if [ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns 2>/dev/null)" = "1" ] || \
     [ "$(cat /proc/sys/kernel/unprivileged_userns_clone 2>/dev/null)" = "0" ]; then EXTRA="--no-sandbox"; fi
fi
APPS="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
mkdir -p "$APPS" 2>/dev/null && cat > "$APPS/natalia-modas.desktop" 2>/dev/null <<FIM
[Desktop Entry]
Type=Application
Name=Natália Modas
Comment=Vendas, estoque, clientes e nota fiscal
Exec="$D/abrir.sh" %U
Icon=$D/resources/app/icone.png
Terminal=false
Categories=Office;
StartupWMClass=natalia-modas
FIM
exec "$D/natalia-modas" $EXTRA "$@"
