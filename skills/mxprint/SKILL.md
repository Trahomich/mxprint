---
name: mxprint
description: Install and use mxprint to print images or text on an MX10 or similar Bluetooth "cat" thermal printer (57 mm paper, 384 dots wide). Use when the user asks to print something on their mini or thermal printer.
---

# mxprint

`mxprint` is a single binary that prints images and text on a Bluetooth LE "cat" thermal printer
(tested on the MX10). Repo: https://github.com/gecm0/mxprint

## 1. Install (once)

Skip this step if `mxprint -version` already works.

Pick the file for this machine (`uname -sm` on macOS/Linux):

| System | File |
|---|---|
| macOS, Apple Silicon (`Darwin arm64`) | `mxprint-darwin-arm64` |
| macOS, Intel (`Darwin x86_64`) | `mxprint-darwin-amd64` |
| Linux x86-64 / ARM64 | `mxprint-linux-amd64` / `mxprint-linux-arm64` |
| Windows | `mxprint-windows-amd64.exe` |

```sh
mkdir -p ~/.local/bin
curl -fL -o ~/.local/bin/mxprint https://github.com/gecm0/mxprint/releases/latest/download/<file>
chmod +x ~/.local/bin/mxprint
~/.local/bin/mxprint -version
```

If `~/.local/bin` is not on `PATH`, call it by its full path or tell the user how to add it.
Downloading with `curl` avoids macOS Gatekeeper. If the user downloaded it with a browser and macOS
says it "could not verify" it, run `xattr -d com.apple.quarantine <path>`.

## 2. Check the printer (once per session)

- The printer must be **on**. It powers off when idle.
- It takes **one connection at a time**. If the web app or the phone app is connected, mxprint
  cannot find it.
- **macOS**: Bluetooth permission belongs to the app that runs the command (Terminal, iTerm,
  VS Code, the agent's host app). If mxprint fails with `timeout enabling CentralManager`, ask the
  user to turn it on in System Settings > Privacy & Security > Bluetooth and restart that app.
  You cannot grant it yourself.

## 3. Print

**Always preview first.** `-preview out.png` writes the exact dots that would be printed and does
not touch the printer. Show that PNG to the user, then print once they are happy.

```sh
mxprint -preview /tmp/out.png photo.jpg      # check
mxprint photo.jpg                            # print
mxprint -text "Hola!" -size 48 -bold         # text
printf 'Buy:\n- bread\n- milk' | mxprint -text -   # text from stdin
```

Useful flags: `-scale 60` (% of the width), `-rotate 90`, `-align left|center|right`,
`-dither=false` (for line art, logos and text-like images), `-brightness -100..100`,
`-darkness 0..200` (default 130; raise it if the print is too light), `-name` (another printer name),
`-feed N` (blank lines fed after the image, 8 lines = 1 mm; default 42, lower it for less blank paper).

Success prints `printed`. The paper is 48 mm printable (384 px), 8 px per mm.

## Making images to print

- Black on white, high contrast, no large dark areas (they use a lot of heat and paper).
- Line art (outlines, light hatching) prints best with `-dither=false`.
  Photos print best with the default dithering.
- Any width works; it is scaled to 384 px. Portrait shapes use more paper.

## When it fails

| Message | Do this |
|---|---|
| `MX10 not found` | Ask the user to turn the printer on, or to disconnect the web app or phone app, then retry |
| `timeout enabling CentralManager` | macOS Bluetooth permission, see step 2 |
| Paper comes out blank | The paper roll is upside down. Ask the user to flip it |
| Lines missing | Retry with `-delay 60ms` or `-chunk 20` |
| Anything else | Rerun with `-v` and read what the printer answers |
