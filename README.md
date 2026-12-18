# rockchip-flash-tool-cli

A **macOS and Linux** CLI for writing a raw disk image to a Rockchip board
over USB. It speaks the Rockchip download protocol through libusb and embeds
the supported loaders.

```
rockchip-flash-tool-cli [-device <id> [-usb-address <n>]] [-json] <image>
```

**Flashing overwrites the board’s storage.** Put all options before the image
path. If the board is in maskrom, the tool downloads the matching loader,
waits for it to respond, writes the image and resets the board.

## Packages

| Platform | Archive |
| --- | --- |
| macOS arm64 + x86_64 | `rockchip-flash-tool-cli-macos-universal2.tar.gz` |
| Linux arm64 | `rockchip-flash-tool-cli-linux-arm64.tar.xz` |
| Linux x86_64 | `rockchip-flash-tool-cli-linux-x86_64.tar.xz` |

Linux builds target glibc and use the system libusb. On Debian or Ubuntu,
install the runtime package and verify the archive with its companion
`.sha256` file. For x86_64, replace `arm64` below with `x86_64`.

```sh
sudo apt-get install libusb-1.0-0 xz-utils
sha256sum -c rockchip-flash-tool-cli-linux-arm64.tar.xz.sha256
tar -xJf rockchip-flash-tool-cli-linux-arm64.tar.xz
./rockchip-flash-tool-cli -list -json
```

The operator needs read/write access to the USB device before and after
the loader handoff. On a dedicated station with a trusted `plugdev` group,
one option is to install this rule in `/etc/udev/rules.d/70-rockchip-flash.rules`.

```udev
SUBSYSTEM=="usb", ENV{DEVTYPE}=="usb_device", ATTR{idVendor}=="2207", GROUP="plugdev", MODE="0660"
```

This grants the group access to all Rockchip USB devices with VID 2207.
Run `sudo udevadm control --reload-rules` and reconnect the board. After
adding a user to the group, log out and back in.

## Addressing a board

Boards are addressed by the physical socket they occupy, using the same id
format as the DDR CLI so one opaque string works across both tools:

```
002-1.4-2207-350E-NA
 │   │    │    │   └ serial number ("NA" when the board reports none, as in maskrom)
 │   │    │    └ PID
 │   │    └ VID
 │   └ port chain (hub port path)
 └ bus number
```

The **port chain** identifies the physical socket across re-enumeration.
The USB address can change after a reboot or a replug. A serial suffix may
be absent in maskrom, so selection uses the bus, port chain, VID and PID.

`-list` prints attached boards in that format:

```sh
$ rockchip-flash-tool-cli -list
002-1.1-2207-350B-NA	RK3588	Maskrom
002-1.4-2207-350A-NA	RK3566/RK3568	Maskrom
```

The list excludes running-system USB functions such as ADB
(`2207:0006`). It shows unknown RockUSB PIDs for diagnostics. Flashing
requires a supported chip and a matching loader.

### Guard against a board change

`-list -json` adds a numeric `usbAddress` to each `board` event. To bind
an operation to that enumeration, supply `-device` and `-usb-address`
(decimal 1–127). Both one- and two-dash flag forms are accepted.

```sh
./rockchip-flash-tool-cli -device 001-1.1-2207-350A-NA -usb-address 6 -json ./rootfs.img
```

After a DDR probe that reboots the board, use the DDR CLI's
`returnedAddress` for the same device ID. If the field is absent, stop and
confirm the board again. A missing or changed selection fails before writing.
The tool rechecks the enumeration on open even when the flag is omitted.

The loader can re-enumerate at a new address after download. The tool only
reconnects to a unique device on the original bus and full port chain with the
same VID/PID, then verifies loader readiness. Never swap boards during a run.
USB addresses can be reused and cannot prove board identity across a reset.

## Flashing several boards at once

Run **one process per board**, each with its own `-device`. The tool itself is
strictly single-device; concurrency is the caller's to schedule.

```sh
rockchip-flash-tool-cli -list | cut -f1 | \
  xargs -P 8 -I{} rockchip-flash-tool-cli -device {} -json ./rootfs.img
```

Instances share no mutable state: loaders are read from the embedded
filesystem, nothing is written to disk, no lock file is taken, and the image is
opened read-only, so many processes may stream the same file.

### There is no fallback to "the first board"

If `-device` names a board that is not attached, or the socket holds a board
whose VID/PID disagree with the id, the run **fails**. It never falls back to
another board — under concurrent invocation that would pile every station onto
whichever board enumerated first, and a misdirected flash destroys the wrong
board's storage.

With several boards attached and no `-device`, the tool refuses rather than
choosing arbitrarily.

## Structured output

`-json` emits newline-delimited JSON:

```json
{"event":"device","id":"002-1.4-2207-350E-NA","usbAddress":6,"chip":"RK3576","mode":"Maskrom","image":"/tmp/rootfs.img"}
{"event":"progress","written":8388608,"total":268435456,"percent":3}
{"event":"result","ok":true,"exit":0}
```

Progress percentages come from byte counts and are emitted only when the whole
number changes, so they are **monotonic by construction** — callers need no
high-water mark of their own.

## Exit codes

| Code | Meaning |
|-----:|---------|
| 0 | success |
| 1 | usage or internal error (includes "several boards attached, none chosen") |
| 2 | no board attached at all, or unsupported chip |
| 3 | image unreadable |
| 4 | image format not supported (see below) |
| 5 | loader not found for this chip |
| 6 | the write failed |
| 8 | requested board absent, ambiguous or changed, including a mismatched USB address |

8 is deliberately distinct from 2: "the board at this station is missing" is a
station-level fault, while "no boards at all" points at the whole machine.

## Diagnostics

Three flags stop early for troubleshooting; none are needed for a normal flash:

| Flag | Does |
|------|------|
| `-db` | hand the board its loader and stop — the loader handoff on its own |
| `-probe` | confirm the board answers a command, without writing. A board in real maskrom (bootrom) does **not** answer; a board already running a loader does — useful because a running loader still reports maskrom over `bcdUSB`, so `-list` alone cannot tell the two apart |
| `-debug` | trace every USB operation to stderr (entry sizes, CRCs, per-chunk timing, CBW fields, readiness polling) |

## Scope

- **Raw disk images only.** RK firmware containers (`RKFW`/`RKAF`) are refused
  with exit 4: writing one needs partition-table and IDB handling this tool
  does not implement.
- The board must be in **maskrom** or **loader** mode. A maskrom board is
  handed the matching loader first, then written once it comes back.
- Flashing **overwrites the board's storage and is irreversible.**

## How it works

1. Enumerate over libusb; identify the chip by maskrom USB PID and the boot
   stage by `bcdUSB` (`0x0200` maskrom, `0x0201` loader).
2. If in maskrom, send the chip's loader: each 471 (DDR init) and 472
   (usbplug) entry goes out as vendor control transfers in 4096-byte chunks
   with a CRC-16/CCITT-FALSE trailer, honouring each entry's delay. Entry
   payloads are sent byte-for-byte as stored in the container.
3. Wait for the loader to come up: rebind **by port chain** (the USB address
   changes across the handoff, the socket does not) and poll `TEST_UNIT_READY`
   until the loader answers. A heavy loader is not ready the instant transfers
   finish, and it still reports maskrom over `bcdUSB`, so the readiness signal is
   a command response, not a fixed delay. (`rkdeveloptool` sidesteps this by
   running `db` and `wl` as separate commands; folding them into one means
   reproducing the wait `upgrade_tool`'s `DB` does internally.)
4. Write the image with `WRITE_LBA` commands over the rockusb bulk channel
   (USB mass-storage style CBW/CSW framing), then reset.

## Build

Use Go 1.26.1 or later with cgo enabled. The project includes the loaders.

### Linux

Build natively on each target architecture.

```sh
sudo apt-get install build-essential pkg-config libusb-1.0-0-dev xz-utils
go vet ./...
go test ./...
scripts/package-linux.sh [version]   # binary, .tar.xz and .sha256 in dist/
```

### macOS

Install libusb with `brew install libusb`.

```sh
scripts/build.sh [version]   # → dist/rockchip-flash-tool-cli, statically linked
go build .                   # dev build, links libusb dynamically
go test ./...
```

`scripts/build.sh` links libusb from its static archive so the shipped binary
has no external dependency. A universal2 binary needs a libusb archive
containing both architectures; Homebrew ships only the host one, so the script
builds host-only and says so. Note that libusb is LGPL-2.1 — distributing a
statically linked binary carries the obligation to make relinking possible.

## CI and release

Pushes to `feat/linux-cross-platform` and `main`, pull requests targeting
`main` and manual runs build artifacts for all three platforms. Download
`macos-universal2`, `linux-arm64` and `linux-x86_64` from the Actions run.
Each contains an archive and its checksum. Test these packages on the
intended hardware before merging. Only a pushed `v*` tag whose commit is
already on `main` can publish a release after all platform checks pass.

## Layout

```
main.go              CLI, device selection, exit codes, text/JSON reporting
native.go            the flasher: ties USB, loaders and the protocol together
internal/
  usb/               minimal cgo binding to libusb (~10 entry points)
  rkusb/             the Rockchip protocol: loader handoff, CBW/CSW, WriteLBA
  rkloader/          rkbin loader container parser ("BOOT" and "LDR " variants)
  device/            device identity and the shared id format
  chipdb/            PID → chip / loader-prefix table
  loader/            pick the highest-version loader for a chip
  image/             RK-container vs raw image detection
  resource/          go:embed of the rkbin loaders
```
