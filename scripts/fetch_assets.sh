#!/bin/sh
# Copy the real upgrade_tool (darwin) and rkbin loaders from the reference repo into the embed directory.
set -e
SRC="${1:?Usage: fetch_assets.sh <path to rockchip-flash-tool repo>}"
DST="internal/resource/assets"
mkdir -p "$DST/rkbin"
cp "$SRC/tools/darwin/upgrade_tool" "$DST/upgrade_tool"
cp "$SRC"/rkbin/*.bin "$DST/rkbin/"
chmod +x "$DST/upgrade_tool"
echo "assets injected: $(ls "$DST") ; rkbin file count $(ls "$DST/rkbin" | wc -l)"
