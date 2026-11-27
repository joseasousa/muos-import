#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."

sh package.sh

muos=dist/muos/MUOS/application/SaveSync
knulli=dist/knulli/roms/ports
export LC_ALL=C
aarch64-linux-gnu-readelf -h "$muos/savesync" | grep -q 'Machine:.*AArch64'
aarch64-linux-gnu-readelf -d "$muos/savesync" | grep -Fq 'libSDL2-2.0.so.0'
cmp "$muos/savesync" "$knulli/SaveSync/savesync"
sh -n "$muos/launch.sh"
sh -n "$knulli/SaveSync.sh"

mkdir -p dist/release
tar -czf dist/release/SaveSync-muOS-arm64.tar.gz -C dist/muos MUOS
tar -czf dist/release/SaveSync-KNULLI-arm64.tar.gz -C dist/knulli roms
cd dist/release
sha256sum SaveSync-muOS-arm64.tar.gz SaveSync-KNULLI-arm64.tar.gz > SHA256SUMS
sha256sum -c SHA256SUMS
