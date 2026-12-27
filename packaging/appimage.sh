#!/usr/bin/env bash
# Baut dist/Hearthguard-x86_64.AppImage: Eltern-App samt Qt, Agent und
# Kommandozeile in einer Datei. Gebaut wird in einem Container (nur podman nötig).
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ${1:-} != --im-container ]]; then
  podman build -t hearthguard-appimage -f packaging/Containerfile.appimage packaging
  mkdir -p dist
  # label=disable: SELinux ließe den Container sonst nicht an den Quellordner
  exec podman run --rm --security-opt label=disable -v "$PWD:/src:ro" -v "$PWD/dist:/out" \
    -v hearthguard-appimage-cache:/cache hearthguard-appimage /src/packaging/appimage.sh --im-container
fi

dir=$(mktemp -d)/AppDir
mkdir -p "$dir/usr/bin"
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o "$dir/usr/bin/" ./cmd/hearthguard ./cmd/hearthguard-agent
(cd desktop && go build -trimpath -ldflags '-s -w' -o "$dir/usr/bin/hearthguard-app" .)
cp desktop/icon.svg /tmp/hearthguard.svg

# Zusätzlich zu dem, was das Programm direkt braucht: SVG (Symbole) und Wayland
export EXTRA_QT_MODULES=svg EXTRA_PLATFORM_PLUGINS='libqwayland-generic.so;libqwayland-egl.so'
linuxdeploy --appdir "$dir" -e "$dir/usr/bin/hearthguard-app" \
  -d packaging/hearthguard-app.desktop -i /tmp/hearthguard.svg --plugin qt
# Ohne diese Plugins erscheint unter Wayland kein Fenster; plugin-qt vergisst sie
qt=$(qmake6 -query QT_INSTALL_PLUGINS)
cp -r "$qt"/wayland-{shell-integration,decoration-client,graphics-integration-client} "$dir/usr/plugins/"
deps=()
for d in "$dir"/usr/plugins/wayland-*; do deps+=(--deploy-deps-only "$d"); done
linuxdeploy --appdir "$dir" "${deps[@]}"
install -Dm644 LICENSE "$dir/usr/share/licenses/hearthguard/LICENSE"
ARCH=x86_64 appimagetool --no-appstream --runtime-file /opt/runtime "$dir" /out/Hearthguard-x86_64.AppImage
