#!/bin/bash
# Crea l'exe per Windows da Mac, Linux o Windows (Git Bash). Serve Go: https://go.dev/dl/
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p pagina build
cp win.js pagina/win.js
sed 's|<meta charset="utf-8">|<meta charset="utf-8"><script src="win.js"></script>|; s|window.webkit\&\&webkit.messageHandlers\&\&webkit.messageHandlers.iu|window.iuHost|' ../Risorse/index.html > pagina/index.html
grep -q 'h=window.iuHost;' pagina/index.html || { echo "index.html è cambiato: controlla la funzione send"; exit 1; }
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64 --in winres/winres.json
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -tags desktop,production \
  -ldflags "-s -w -H windowsgui" -o "build/Avvio Stazione IU6CWS.exe" .
echo "Fatto: build/Avvio Stazione IU6CWS.exe"
