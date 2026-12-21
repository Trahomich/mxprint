# mxprint

Prints images and text on an MX10 mini thermal printer over Bluetooth LE, from the terminal.
No browser, no phone app. It speaks the same "51 78" protocol as the web app in `../src`
(reverse engineered from the Fun Print app, see the [protocol notes](../README.md#protocol)).

## Install

Download the binary for your system from the
[latest release](https://github.com/gecm0/mxprint/releases/latest):

| System | File |
|---|---|
| macOS, Apple Silicon (M1 and later) | `mxprint-darwin-arm64` |
| macOS, Intel | `mxprint-darwin-amd64` |
| Linux x86-64 / ARM64 | `mxprint-linux-amd64` / `mxprint-linux-arm64` |
| Windows | `mxprint-windows-amd64.exe` |

On macOS, the quickest way (curl does not trigger Gatekeeper, see below):

```sh
curl -L -o mxprint https://github.com/gecm0/mxprint/releases/latest/download/mxprint-darwin-arm64
chmod +x mxprint
sudo mv mxprint /usr/local/bin/   # optional, to run it from anywhere
mxprint -version
```

Linux and Windows builds compile but have not been tested with a printer yet.

### macOS: "Apple could not verify mxprint"

The binaries are **not signed or notarized by Apple** (that needs a paid Apple Developer account).
If you download the file with a browser, macOS marks it as quarantined and refuses to run it.
The tool cannot print any hint here, because macOS blocks it before it starts. Fix it once:

```sh
xattr -d com.apple.quarantine ./mxprint
```

Or try to run it, then go to System Settings > Privacy & Security and click **Open Anyway**.
Downloading with `curl` as above avoids the problem entirely.

### macOS: Bluetooth permission

macOS gives Bluetooth access to the **app that runs mxprint** (Terminal, iTerm, VS Code...),
not to mxprint itself. The first time, macOS should ask. If it does not, or you said no,
mxprint stops with `bluetooth: timeout enabling CentralManager` and prints the fix:

System Settings > Privacy & Security > Bluetooth > turn on your terminal app
(or add it with **+**), then restart that app.

## Build from source

Needs Go 1.27+ (see go.mod). macOS builds need cgo (CoreBluetooth), so they must be built on a Mac.

```sh
cd cli
go build -o mxprint .
go test ./...   # protocol bytes vs. literal hex taken from the original app
```

## Releases

Push a tag and GitHub Actions (`.github/workflows/release-cli.yml`) builds every platform and
publishes a release with checksums:

```sh
git tag cli/v0.1.0
git push origin cli/v0.1.0
```

## Usage

```sh
mxprint photo.jpg                          # image, full width, dithered
mxprint -rotate 90 -scale 60 photo.jpg     # rotated clockwise, 60% wide, centered
mxprint -text "Hola!" -bold -size 48       # text
mxprint -text "Total: 12 €" -align right
cat list.txt | mxprint -text -             # text from stdin
mxprint -preview out.png photo.jpg         # only write the result to a PNG, do not print
```

Always check with `-preview` first. The PNG has exactly the dots that would be printed
(1 dot = 1 pixel, 384 px = 48 mm, 8 px = 1 mm). It cannot show darkness: that is heat, not dots.

Images: PNG, JPEG, GIF, WebP. Transparent pixels count as white paper.
Text uses the Go fonts embedded in the binary: accents and ñ work, emoji do not.

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `-text` | | Text to print instead of an image. `-` reads stdin |
| `-size` | 18 | Text size in px |
| `-bold` | false | Bold text |
| `-align` | left (text), center (image) | `left`, `center` or `right` |
| `-rotate` | 0 | Image rotation, clockwise: 0, 90, 180, 270 |
| `-scale` | 100 | Image width, % of the printable 48 mm |
| `-dither` | true | Floyd-Steinberg dithering for images. Text is never dithered |
| `-brightness` | 0 | -100..100, applied before dithering |
| `-darkness` | 130 | 0..200. Sets density (F2) and energy (AF = 6000 + darkness × 70) |
| `-feed` | 22 | Blank lines fed after the image, as two feeds like the app. 8 lines = 1 mm (the app sends 96) |
| `-preview` | | Write the 1-bit result to this PNG and exit |
| `-name` | MX10 | Printer Bluetooth name (case-insensitive) |
| `-chunk` | 50 | Bytes per Bluetooth write |
| `-delay` | 10ms | Pause after each write. The app pauses 30 ms; on an MX10 10 ms prints without loss |
| `-v` | false | Log every notification from the printer |
| `-version` | | Print the version and exit |

## How it prints

1. Scans until it sees an advertisement named `-name` (up to 30 s), then connects.
2. Uses characteristic `ae01` to write and `ae02` for notifications.
   `ae01` only accepts write-without-response.
3. Sends a status request and waits 2 s in case the printer sends its anti-clone challenge
   (`51 78 D6`). The answer goes out before the job, never in the middle: a split packet would
   corrupt the image lines. The MX10 tested so far never asks.
4. Sends the job in `-chunk` byte pieces with a `-delay` pause, and holds while the printer
   signals flow control (`51 78 AE`).
5. Waits for the reply to the job's last status request and prints `printed`.

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| `MX10 not found` | It is off or asleep (it powers off when idle): turn it on. Or it is busy: it only accepts one connection, close the web app tab and the phone app |
| Paper comes out blank | Paper roll loaded upside down: the thermal side must face the print head |
| Paper feeds but lines are missing | Raise `-delay` (60ms) or lower `-chunk` (20) |
| Too light / too dark | `-darkness`, 0..200 |
| Blank paper after the print | Lower `-feed`: blank lines fed after the image, 8 lines = 1 mm |
| `timeout enabling CentralManager` | macOS Bluetooth permission missing, see Install |
| "Apple could not verify mxprint" | Unsigned binary in quarantine, see Install |
| Anything else | Run with `-v` and look at what the printer answers |
