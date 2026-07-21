#!/bin/sh
# Copy the real upgrade_tool (darwin) and ONLY the supported loaders from the
# reference repo into the embed directory. The loader prefixes below must mirror
# internal/chipdb's table (one per supported, auto-detectable chip); loaders for
# unsupported chips are deliberately not embedded.
set -e
SRC="${1:?Usage: fetch_assets.sh <path to rockchip-flash-tool repo>}"
DST="internal/resource/assets"

# Loader prefixes for the 20 auto-detectable chips in internal/chipdb.
PREFIXES="rk356x_spl_loader rk3588_spl_loader rk3528_spl_loader rk3562_spl_loader \
rk3576_spl_loader rk3506_spl_loader rk3399_loader rk3368_loader rk3308_loader \
rk3326_loader rk3366_loader rk3328_loader rk322x_loader rk3288_loader \
rk3126_loader rk3128_loader rk3188_loader rk3036_loader rk1808_loader rv110x_loader"

rm -rf "$DST/rkbin"
mkdir -p "$DST/rkbin"
cp "$SRC/tools/darwin/upgrade_tool" "$DST/upgrade_tool"
chmod +x "$DST/upgrade_tool"

for p in $PREFIXES; do
	# Match "<prefix>_v*.bin" (versioned) — the runtime loader.Find guard rejects
	# unrelated siblings like rk322x_loader_at, so an over-match here is harmless.
	for f in "$SRC"/rkbin/"$p"_v*.bin; do
		[ -e "$f" ] && cp "$f" "$DST/rkbin/"
	done
done

echo "assets injected: upgrade_tool + $(ls "$DST/rkbin" | wc -l | tr -d ' ') loaders"
