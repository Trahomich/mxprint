# mxprint

Prints images and text on an MX10 mini thermal printer over Bluetooth LE, from the terminal.
No browser, no phone app. It speaks the same "51 78" protocol as the web app in `../src`
(reverse engineered from Fun Print, see `../docs/fun-print-analysis.md`).

## Build

Needs Go 1.27+ (see go.mod) on macOS (Linux and Windows should work too through `tinygo.org/x/bluetooth`, untested).

```sh
cd cli
go build -o mxprint .
go test ./...   # protocol bytes vs. literal hex taken from the original app
```

The first run asks macOS for Bluetooth permission. It is granted to the app that launches the
command (Terminal, T3 Code...): System Settings > Privacy & Security > Bluetooth.
Without it you get `timeout enabling CentralManager`.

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
| `-size` | 32 | Text size in px |
| `-bold` | false | Bold text |
| `-align` | left (text), center (image) | `left`, `center` or `right` |
| `-rotate` | 0 | Image rotation, clockwise: 0, 90, 180, 270 |
| `-scale` | 100 | Image width, % of the printable 48 mm |
| `-dither` | true | Floyd-Steinberg dithering for images. Text is never dithered |
| `-brightness` | 0 | -100..100, applied before dithering |
| `-darkness` | 130 | 0..200. Sets density (F2) and energy (AF = 6000 + darkness × 70) |
| `-preview` | | Write the 1-bit result to this PNG and exit |
| `-name` | MX10 | Printer Bluetooth name (case-insensitive) |
| `-chunk` | 50 | Bytes per Bluetooth write |
| `-delay` | 30ms | Pause after each write, same as the original app |
| `-v` | false | Log every notification from the printer |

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
| `MX10 not found` | It only accepts one connection. Disconnect the web app (close the tab) and the phone app |
| Paper comes out blank | Paper roll loaded upside down: the thermal side must face the print head |
| Paper feeds but lines are missing | Raise `-delay` (60ms) or lower `-chunk` (20) |
| Too light / too dark | `-darkness`, 0..200 |
| `timeout enabling CentralManager` | macOS Bluetooth permission missing, see Build |
| Anything else | Run with `-v` and look at what the printer answers |
