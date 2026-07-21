#!/bin/sh
# 从参考仓库拷入真 upgrade_tool(darwin)与 rkbin loader 到 embed 目录。
set -e
SRC="${1:?用法: fetch_assets.sh <rockchip-flash-tool 仓库路径>}"
DST="internal/resource/assets"
mkdir -p "$DST/rkbin"
cp "$SRC/tools/darwin/upgrade_tool" "$DST/upgrade_tool"
cp "$SRC"/rkbin/*.bin "$DST/rkbin/"
chmod +x "$DST/upgrade_tool"
echo "assets 注入完成: $(ls "$DST") ; rkbin 文件数 $(ls "$DST/rkbin" | wc -l)"
