#!/usr/bin/env bash
# Builds dist/Hearthguard-x86_64.AppImage: parent app with Qt, agent and command
# line in a single file. The build runs in a container (only podman needed).
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ${1:-} != --in-container ]]; then
  podman build -t hearthguard-appimage -f packaging/Containerfile.appimage packaging
  mkdir -p dist
  screen/build.sh
  # label=disable: otherwise SELinux keeps the container out of the source folder
  exec podman run --rm --security-opt label=disable -v "$PWD:/src:ro" -v "$PWD/dist:/out" \
    -v hearthguard-appimage-cache:/cache hearthguard-appimage /src/packaging/appimage.sh --in-container
fi

dir=$(mktemp -d)/AppDir
mkdir -p "$dir/usr/bin"
CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o "$dir/usr/bin/" ./cmd/hearthguard ./cmd/hearthguard-agent ./cmd/hearthguard-screen
(cd desktop && go build -trimpath -ldflags '-s -w' -o "$dir/usr/bin/hearthguard-app" .)
install -m 0755 dist/hearthguard-video "$dir/usr/bin/"
cp desktop/icon.svg /tmp/hearthguard.svg

# In addition to what the program needs directly: SVG (icons) and Wayland
export EXTRA_QT_MODULES=svg EXTRA_PLATFORM_PLUGINS='libqwayland-generic.so;libqwayland-egl.so'
linuxdeploy --appdir "$dir" -e "$dir/usr/bin/hearthguard-app" \
  -d packaging/hearthguard-app.desktop -i /tmp/hearthguard.svg --plugin qt
# Without these plugins no window appears under Wayland; plugin-qt omits them
qt=$(qmake6 -query QT_INSTALL_PLUGINS)
cp -r "$qt"/wayland-{shell-integration,decoration-client,graphics-integration-client} "$dir/usr/plugins/"
deps=()
for d in "$dir"/usr/plugins/wayland-*; do deps+=(--deploy-deps-only "$d"); done
linuxdeploy --appdir "$dir" "${deps[@]}"
install -Dm644 LICENSE "$dir/usr/share/licenses/hearthguard/LICENSE"
ARCH=x86_64 appimagetool --no-appstream --runtime-file /opt/runtime "$dir" /out/Hearthguard-x86_64.AppImage
