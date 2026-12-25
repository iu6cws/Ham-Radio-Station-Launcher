#!/bin/bash
# Compila "Avvio Stazione IU6CWS.app" e la apre.
# Servono solo i Command Line Tools di Apple: xcode-select --install
set -euo pipefail
cd "$(dirname "$0")"
if ! xcrun --find swiftc >/dev/null 2>&1; then
  echo "Manca il compilatore. Esegui prima:  xcode-select --install"; exit 1
fi
NOME="Avvio Stazione IU6CWS.app"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
APP="$TMP/$NOME"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources" build
echo "Compilo…"
if ! xcrun swiftc -O -target "$(uname -m)-apple-macos13.0" Sorgenti/*.swift \
    -framework Cocoa -framework WebKit -o "$APP/Contents/MacOS/AvvioStazione" 2>&1 | tee build/compila.log; then
  echo "Compilazione non riuscita: vedi build/compila.log"; exit 1
fi
cp Risorse/Info.plist "$APP/Contents/"
cp Risorse/index.html Risorse/AppIcon.icns "$APP/Contents/Resources/"
xattr -cr "$APP"
codesign --force --sign - "$APP"
rm -rf "build/$NOME"
ditto "$APP" "build/$NOME"
echo "Fatto: build/$NOME"
open "build/$NOME"
