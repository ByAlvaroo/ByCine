#!/bin/bash
# Compila ByCine.exe y prepara ByCine.zip con FFmpeg dentro. Lo usa GitHub Actions; también sirve en Linux.
set -euo pipefail
cd "$(dirname "$0")"
FFMPEG_SHA=c5d528e1daa9c17c71d7a600c31e1a0983ca739a20dd014159b2b7431b0b1ea7
FFPROBE_SHA=97992b5e3b651c7df625831fd369eecc5ec0e9532ac98921138b1c4fbc8de96e
T=$(mktemp -d); SALE="$(cd .. && pwd)/sale"; rm -rf "$SALE"; mkdir -p "$SALE" "$T/ByCine/ffmpeg"

go vet . && go test .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o "$T/base.exe" .

# Icono, versión y manifiesto
cp recursos.mjs icono.ico "$T/"
(cd "$T" && npm init -y >/dev/null && npm i --silent --no-audit --no-fund resedit@3.1.1 pe-library@2.0.3 && node recursos.mjs base.exe ByCine/ByCine.exe)

# FFmpeg y FFprobe para Windows (compilados por gyan.dev), siempre las mismas versiones y comprobadas
python3 -m pip download imageio-ffmpeg==0.8.2 --platform win_amd64 --python-version 3.11 --only-binary=:all: --no-deps -q -d "$T"
(cd "$T" && npm pack --silent @ffprobe-installer/win32-x64@5.1.0 >/dev/null)
echo "$FFMPEG_SHA  $(ls "$T"/imageio_ffmpeg-*.whl)" | sha256sum -c -
echo "$FFPROBE_SHA  $(ls "$T"/ffprobe-installer-*.tgz)" | sha256sum -c -
unzip -p "$T"/imageio_ffmpeg-*.whl 'imageio_ffmpeg/binaries/ffmpeg-win-x86_64-*.exe' > "$T/ByCine/ffmpeg/ffmpeg.exe"
tar xzf "$T"/ffprobe-installer-*.tgz -C "$T" package/ffprobe.exe && mv "$T/package/ffprobe.exe" "$T/ByCine/ffmpeg/"
cp LEEME.txt "$T/ByCine/"

(cd "$T" && zip -qr -9 "$SALE/ByCine.zip" ByCine)
ls -l "$SALE"
rm -rf "$T"
