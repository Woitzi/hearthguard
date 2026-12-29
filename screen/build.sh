#!/usr/bin/env bash
# Builds dist/hearthguard-video, the video part of the remote screen, in a container (only
# podman needed).
#   screen/build.sh         build
#   screen/build.sh --test  also check the colors on every graphics card of this PC
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ${1:-} != --in-container ]]; then
  podman build -q -t hearthguard-video -f packaging/Containerfile.video packaging
  mkdir -p dist
  podman run --rm --security-opt label=disable -v "$PWD:/src:ro" -v "$PWD/dist:/out" \
    hearthguard-video /src/screen/build.sh --in-container /out/hearthguard-video
  if [[ ${1:-} == --test ]]; then
    for node in /dev/dri/renderD*; do dist/hearthguard-video test "$node"; done
  fi
  exit
fi
# x264 and FFmpeg go in, so nothing has to be installed on the managed PC; EGL is loaded
# while running because it belongs to the driver of the graphics card
gcc -O2 -ftree-vectorize -fopenmp -Wall -Wextra -Wno-unused-parameter -Wno-missing-field-initializers -s -o "$2" screen/video.c \
  -I/opt/ffmpeg/include -I/opt/x264/include -I/usr/include/libdrm -L/opt/ffmpeg/lib -L/opt/x264/lib \
  -Wl,-Bstatic -lavcodec -lavutil -lx264 -lgomp -Wl,-Bdynamic -ldrm -lm -lpthread -ldl
