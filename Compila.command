#!/bin/bash
# Compila "Avvio Stazione IU6CWS.app" e la apre.
# Servono solo i Command Line Tools di Apple: xcode-select --install
# Se cambi il motore e hai Go:  bash Compila.command motore
# Per il pacchetto da pubblicare:  bash Compila.command release
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p build Radio/motore Radio/Client-Windows
exec > >(tee build/compila.log) 2>&1
if ! xcrun --find swiftc >/dev/null 2>&1; then
  echo "Manca il compilatore. Esegui prima:  xcode-select --install"; exit 1
fi
if [ "${1:-}" = "motore" ] || [ ! -f Radio/motore/rigctl-motore ]; then
  if ! command -v go >/dev/null 2>&1; then echo "Per compilare il motore serve Go: https://go.dev/dl/"; exit 1; fi
  (cd Radio/motore-go && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o ../motore/rigctl-motore .
   CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H windowsgui" -o "../Client-Windows/Rigctl Client IU6CWS.exe" ./pc)
fi
NOME="Avvio Stazione IU6CWS.app"
RELEASE="${1:-}"
if [ "$RELEASE" != "release" ] && pgrep -x AvvioStazione >/dev/null; then echo "Chiudi prima Avvio Stazione IU6CWS, poi riprova."; exit 1; fi
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
APP="$TMP/$NOME"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources" "$APP/Contents/Frameworks"
echo "Compilo..."
xcrun swiftc -O -swift-version 5 -target arm64-apple-macos13.0 Sorgenti/*.swift \
  -framework Cocoa -framework WebKit -o "$APP/Contents/MacOS/AvvioStazione"
cp Radio/motore/rigctl-motore "$APP/Contents/MacOS/"
cp Risorse/Info.plist "$APP/Contents/"
cp Risorse/index.html Risorse/AppIcon.icns LICENSE NOTICE.md "$APP/Contents/Resources/"
# rigctld (Hamlib) arriva da WSJT-X: copiato qui, l'app funziona anche se poi togli WSJT-X.
W="/Applications/wsjtx.app/Contents"
if [ "$RELEASE" = "release" ]; then
  # Nel pacchetto pubblico rigctld non c'e' (ha una licenza sua, GPL): l'app usa quello di WSJT-X o di Homebrew.
  rmdir "$APP/Contents/Frameworks"
elif [ -f "$W/MacOS/rigctld-wsjtx" ] && [ -f "$W/Frameworks/libusb-1.0.0.dylib" ]; then
  cp "$W/MacOS/rigctld-wsjtx" "$APP/Contents/MacOS/rigctld"
  cp "$W/Frameworks/libusb-1.0.0.dylib" "$APP/Contents/Frameworks/"
  chmod u+w "$APP/Contents/MacOS/rigctld" "$APP/Contents/Frameworks/libusb-1.0.0.dylib"
  codesign --force --sign - "$APP/Contents/Frameworks/libusb-1.0.0.dylib"
  codesign --force --sign - "$APP/Contents/MacOS/rigctld"
else
  rmdir "$APP/Contents/Frameworks"
  echo "WSJT-X non trovato in Applicazioni: l'app cerchera' un rigctld gia' installato."
fi
chmod +x "$APP/Contents/MacOS/"*
xattr -cr "$APP"
codesign --force --sign - "$APP/Contents/MacOS/rigctl-motore"
codesign --force --sign - "$APP"
codesign --verify --deep --strict "$APP" && echo "firma ok"
if [ -f "$APP/Contents/MacOS/rigctld" ]; then "$APP/Contents/MacOS/rigctld" --version; fi
if [ "$RELEASE" = "release" ]; then
  V="$(/usr/libexec/PlistBuddy -c 'Print CFBundleShortVersionString' "$APP/Contents/Info.plist")"
  D="build/Release-$V"; mkdir -p "$D"
  ditto -c -k --norsrc --keepParent "$APP" "$D/AvvioStazione-$V-macOS-arm64.zip"
  echo "OK FINITO: $D/AvvioStazione-$V-macOS-arm64.zip"
  open "$D"
  exit 0
fi
"$APP/Contents/MacOS/rigctl-motore" -schede || true
rm -rf "build/$NOME"
ditto "$APP" "build/$NOME"
echo "OK FINITO: build/$NOME  (trascinala in Applicazioni)"
open "build/$NOME"
