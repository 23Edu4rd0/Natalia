#!/bin/sh
# Copia a tela do app (pasta web/), as autoridades ICP-Brasil e o ícone para dentro de pc/embutido,
# que vai embutido no programa (um arquivo só).
set -e
cd "$(dirname "$0")"
rm -rf embutido && mkdir -p embutido/web embutido/icp
for f in index.html fiscal.js sefaz.js nuvem.js nuvem-config.js icon.svg; do cp "../web/$f" embutido/web/; done
cp -r ../web/fonts ../web/lib embutido/web/
cp ../android/icp/*.crt embutido/icp/
cp icone.png embutido/
