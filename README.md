# rockchip-flash-tool-cli

A single-command **macOS** CLI that flashes Rockchip boards. Give it one firmware
image; it auto-detects the device, chip, image format, and bootloader, then
prints `===== PASS =====` or `===== FAIL: … =====`.

```
rockchip-flash-tool-cli <image>
```

## Quick start (download & run — no build needed)

The prebuilt universal2 binary is attached to every GitHub Release under a
stable name, so this always fetches the latest:

```sh
BASE=rockchip-flash-tool-cli-macos-universal2.tar.gz
URL=https://github.com/evtest-hash/rockchip-flash-tool-cli/releases/latest/download/$BASE
curl -fsSLO "$URL"                    # keep the original name so the checksum verifies
curl -fsSLO "$URL.sha256"
shasum -a 256 -c "$BASE.sha256"       # integrity check → "OK"
tar -xzf "$BASE"
chmod +x rockchip-flash-tool-cli

./rockchip-flash-tool-cli -h          # self-describing help (purpose, usage, exit codes, chips)
./rockchip-flash-tool-cli <image>     # flash
```

- The binary is ad-hoc signed and run directly from the shell, so there is **no
  Gatekeeper prompt** (that prompt is a Finder/double-click behavior, not a
  command-line exec behavior). `curl` downloads carry no quarantine flag either.
- Run `./rockchip-flash-tool-cli -h` first — it prints everything below in one
  command, so a caller (person or another tool) can self-discover usage.

## Preconditions & safety

- **macOS only** (universal2 binary; x86_64 + arm64).
- The board must be connected over USB and in **Maskrom or Loader mode**. If not,
  the tool reports "no device" (exit 2) — enter Maskrom (hold the maskrom/recovery
  button while plugging USB) or Loader (`adb reboot loader`) and retry.
- Flashing **overwrites the board's storage and is irreversible.** Confirm the
  image and the target board before running.

## Result: check the exit code

`0` success · `1` usage/internal error · `2` no device or unsupported chip ·
`3` image unreadable · `5` loader not found · `6` flash failed.

## How it works

It does not reimplement flashing — it orchestrates the official Rockchip
`upgrade_tool` (embedded) and adds a fool-proof, zero-option shell:

1. **Detect** the device (`upgrade_tool LD`) and identify the chip by its
   maskrom USB PID.
2. **Classify** the image: header `RKFW`/`RKAF` → RK firmware; else → raw image.
3. **Flash**: RK firmware → `UF` (image carries its own loader); raw image → in
   Maskrom auto-download the matching loader (`DB`), then `WL 0`, then reset (`RD`).
4. Success is determined **solely by `upgrade_tool`'s exit code** (0 = success);
   progress is upgrade_tool's own output, passed straight through.

## Supported chips (auto-detected by USB PID)

`RK3566/RK3568` · `RK3588` · `RK3528` · `RK3562` · `RK3576` · `RK3506` ·
`RK3399` · `RK3368` · `RK3308` · `RK3326` · `RK3366` · `RK3328` ·
`RK3228/RK3229` · `RK3288` · `RK3126` · `RK3128` · `RK3188` · `RK3036` ·
`RK1808` · `RV1109`

Chips whose maskrom PID collides with a sibling (e.g. RV1126/RV1106) or is
unknown are intentionally out of scope — they cannot be auto-distinguished
safely, and the tool never guesses a loader.

> Note: RK3528 (0x350c) and RK3562 (0x350d) PID assignments are inferred (xrock +
> elimination), not verified on real silicon.

## Build from source (for development)

Requirements: macOS, Go 1.26+. The embedded `upgrade_tool` and loaders are
vendored, so a clean clone builds with no extra steps:

```sh
scripts/build.sh [version]   # → dist/rockchip-flash-tool-cli (universal2, ad-hoc signed)
go build .                   # native-arch dev build
```

## Layout

```
main.go              entry point + orchestration (+ self-describing -h/-version)
internal/
  image/             RK-vs-raw image detection
  device/            upgrade_tool LD output parsing
  chipdb/            PID → chip / loader-prefix table
  loader/            pick the highest-version loader by prefix
  tool/              upgrade_tool wrapper (exit-code success, pty pass-through)
  resource/          go:embed + extract upgrade_tool and loaders to a tempdir
    assets/          vendored upgrade_tool + rkbin loaders
scripts/
  build.sh           universal2 build + ad-hoc codesign
  fetch_assets.sh    refresh the vendored upgrade_tool + loaders (occasional)
.github/workflows/   CI (test + build) and Release (tag v* → signed universal2)
```

## Refreshing the embedded assets

The vendored `upgrade_tool` and loaders change rarely. To refresh them from a
reference `rockchip-flash-tool` checkout (only supported loaders are copied):

```sh
scripts/fetch_assets.sh /path/to/rockchip-flash-tool
```
