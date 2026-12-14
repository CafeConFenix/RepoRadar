#!/bin/sh
# Genera dist/RepoRadar.exe y el instalador. Necesita Go, windres (MinGW) y NSIS.
set -e
cd "$(dirname "$0")"
VERSION=$(tr -d ' \r\n' < VERSION)
go vet ./...
go test ./...
(cd installer &&
  sed "s/VERNUM/$(echo "$VERSION" | tr . ,),0/; s/VERTEXT/$VERSION/" app.rc > app.gen.rc &&
  x86_64-w64-mingw32-windres --preprocessor=cat app.gen.rc -O coff -o ../rsrc_windows_amd64.syso &&
  rm app.gen.rc)
mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/RepoRadar.exe .
(cd installer && makensis -V2 -INPUTCHARSET UTF8 -DVERSION="$VERSION" setup.nsi)
