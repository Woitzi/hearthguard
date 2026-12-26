#!/usr/bin/env bash
# Baut die Eltern-App (Qt) und die beiden Kommandozeilen-Programme nach dist/.
# Die App braucht Qt-6-Entwicklerdateien und einen C++-Compiler. Auf Bazzite und
# anderen Atomic-Systemen in einer Distrobox bauen (einmalig einrichten):
#   distrobox create -n hearthguard-build -i registry.fedoraproject.org/fedora:latest
#   distrobox enter hearthguard-build -- sudo dnf install -y qt6-qtbase-devel gcc-c++ golang
# Danach: desktop/bauen.sh   (erkennt die Box selbst)
set -euo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=${GOTOOLCHAIN:-go1.27.5}
if ! pkg-config --exists Qt6Widgets 2>/dev/null && command -v distrobox >/dev/null; then
  exec distrobox enter hearthguard-build -- "$PWD/desktop/bauen.sh"
fi
mkdir -p dist
# ohne cgo: eigenständige Programme, laufen auf jeder Linux-Distribution (auch ältere glibc, musl)
CGO_ENABLED=0 go build -ldflags '-s -w' -o dist/ ./cmd/hearthguard ./cmd/hearthguard-agent
(cd desktop && go build -ldflags '-s -w' -o ../dist/hearthguard-app .)
ls -la dist/
