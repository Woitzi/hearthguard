#!/usr/bin/env bash
# Builds the parent app (Qt) and the two command-line programs into dist/.
# The app needs the Qt 6 development files and a C++ compiler. On Bazzite and
# other atomic systems build in a Distrobox (set up once):
#   distrobox create -n hearthguard-build -i registry.fedoraproject.org/fedora:latest
#   distrobox enter hearthguard-build -- sudo dnf install -y qt6-qtbase-devel gcc-c++ golang
# Then: desktop/build.sh   (finds the box by itself)
set -euo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=${GOTOOLCHAIN:-go1.27.5}
if [[ screen/video.c -nt dist/hearthguard-video || screen/build.sh -nt dist/hearthguard-video || packaging/Containerfile.video -nt dist/hearthguard-video ]] && command -v podman >/dev/null; then screen/build.sh; fi # remote screen
if ! pkg-config --exists Qt6Widgets 2>/dev/null && command -v distrobox >/dev/null; then
  exec distrobox enter hearthguard-build -- "$PWD/desktop/build.sh"
fi
mkdir -p dist
# without cgo: self-contained programs that run on any Linux distribution (also older glibc, musl)
CGO_ENABLED=0 go build -ldflags '-s -w' -o dist/ ./cmd/hearthguard ./cmd/hearthguard-agent ./cmd/hearthguard-screen
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o dist/Hearthguard-Pair-x86_64 ./cmd/hearthguard-pair # only shows a code
(cd desktop && go build -ldflags '-s -w' -o ../dist/hearthguard-app .)
ls -la dist/
