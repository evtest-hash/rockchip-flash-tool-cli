# rockchip-flash-tool-cli

A single-command macOS CLI that flashes Rockchip boards. It abstracts away the
Rockchip flashing details — device detection, chip identification, image format,
and bootloader selection — behind one command:

```
rockchip-flash-tool-cli <image>
```

You give it an image; it figures out the rest and prints `===== PASS =====` or
`===== FAIL: … =====`.

## How it works

The tool does not reimplement flashing — it orchestrates the official Rockchip
`upgrade_tool` (bundled/embedded) and adds a fool-proof, zero-option shell:

1. **Detect** the connected device (`upgrade_tool LD`) and identify the chip by
   its maskrom USB PID.
2. **Classify** the image: header `RKFW`/`RKAF` → Rockchip firmware; anything
   else → raw image.
3. **Flash**:
   - RK firmware → `UF` (the update image carries its own loader).
   - Raw image → in Maskrom, auto-download the matching loader (`DB`) first,
     then `WL 0`, then reset (`RD`).
4. Success is determined **solely by `upgrade_tool`'s exit code** (0 = success).
   Flashing progress is upgrade_tool's own output, passed straight through.

The board must be in **Maskrom or Loader mode** for it to be detected.

## Build

Requirements: macOS, Go 1.26+. The embedded `upgrade_tool` and loaders are
vendored, so a clean clone builds with no extra steps.

```sh
scripts/build.sh        # → dist/rockchip-flash-tool-cli (universal2, ad-hoc signed)
```

`go build .` also works for a native-arch binary during development.

## Usage

```sh
rockchip-flash-tool-cli /path/to/update.img     # RK firmware  → UF
rockchip-flash-tool-cli /path/to/raw.img        # raw image    → WL 0
```

Exit codes (for MES / scripting): `0` success · `1` usage/internal error ·
`2` no device or unsupported chip · `3` image unreadable · `5` loader not
found · `6` flash failed.

### macOS Gatekeeper

The binary is ad-hoc signed. When copied to another Mac it may be quarantined;
clear it once with:

```sh
xattr -dr com.apple.quarantine ./rockchip-flash-tool-cli
```

(Ad-hoc signing suffices for internal/lab copy-over. Distributing via download
would additionally require Developer ID signing + notarization.)

## Supported chips

Only SoCs with a unique maskrom PID (so they can be auto-detected) and a
bundled loader are supported:

`RK3566/RK3568` · `RK3588` · `RK3528` · `RK3562` · `RK3576` · `RK3506` ·
`RK3399` · `RK3368` · `RK3308` · `RK3326` · `RK3366` · `RK3328` ·
`RK3228/RK3229` · `RK3288` · `RK3126` · `RK3128` · `RK3188` · `RK3036` ·
`RK1808` · `RV1109`

Chips whose maskrom PID collides with a sibling (e.g. RV1126/RV1106) or is
unknown are intentionally out of scope — they cannot be auto-distinguished
safely, and the tool never guesses a loader.

> Note: the RK3528 (0x350c) and RK3562 (0x350d) PID assignments are inferred
> (from xrock + elimination), not verified on real silicon.

## Layout

```
main.go              entry point + orchestration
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
```

## Refreshing the embedded assets

The vendored `upgrade_tool` and loaders change rarely. To refresh them from a
reference `rockchip-flash-tool` checkout (only the supported loaders are copied):

```sh
scripts/fetch_assets.sh /path/to/rockchip-flash-tool
```
