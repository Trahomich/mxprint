# mxprint

Print on an **MX10 mini thermal printer** (and likely other "51 78" cat-printer models) without
the Fun Print phone app. No ads, no account, no cloud.

<p align="center"><img src="docs/screenshot.png" alt="mxprint web app: controls on the left, an illustration of Yiyi the dog on the paper preview on the right" width="820"></p>

<table>
<tr>
<td width="50%" valign="top">

### 🌐 Web app

**[mxprint.gecm.dev](https://mxprint.gecm.dev)**

Pick or paste an image, or type text. See it on the paper, adjust size, rotation and
darkness, and print over Web Bluetooth. Nothing to install.

Chrome or Edge on desktop or Android.

</td>
<td width="50%" valign="top">

### ⌨️ CLI

**[`mxprint`](cli/README.md)**

```sh
mxprint photo.jpg
mxprint -text "Hola!" -bold
```

One binary for macOS, Linux and Windows. Handy for scripts and AI agents.
`-preview out.png` writes the exact dots it would print:

<img src="docs/sample-text.png" alt="A shopping list rendered at 384 dots wide" width="100%">

</td>
</tr>
</table>

## Quick start

**Web**: open [mxprint.gecm.dev](https://mxprint.gecm.dev), turn the printer on,
click **Conectar impresora** and pick `MX10`. No pairing in system settings is needed.

**CLI** (macOS, Apple Silicon):

```sh
curl -L -o mxprint https://github.com/gecm0/mxprint/releases/latest/download/mxprint-darwin-arm64
chmod +x mxprint
./mxprint -text "Hola!"
```

Other systems, Gatekeeper and the Bluetooth permission: see [cli/README.md](cli/README.md).

**Over the network**: [`mxprintd`](server/README.md) takes text or an image over HTTP and hands it
to `mxprint`, and serves the printer to AI agents as MCP tools; `mxkeep` keeps the printer awake.

## Use it from an AI agent

Let Claude Code, Codex, Cursor or any agent with a terminal install mxprint and print for you.
Paste this into the agent:

```text
Read https://raw.githubusercontent.com/gecm0/mxprint/main/skills/mxprint/SKILL.md and follow it:
install mxprint on this machine, then print what I ask on my thermal printer.
Always show me the preview before printing.
```

The instructions in [`skills/mxprint/SKILL.md`](skills/mxprint/SKILL.md) cover installing,
the macOS Bluetooth permission, previewing, printing and common errors.

For Claude Code, install it as a skill so it is always available:

```sh
mkdir -p ~/.claude/skills/mxprint
curl -fsSL -o ~/.claude/skills/mxprint/SKILL.md \
  https://raw.githubusercontent.com/gecm0/mxprint/main/skills/mxprint/SKILL.md
```

Then just ask: *"print a cozy drawing of a dog on my printer"*.

## Which printers?

The cheap Bluetooth "**cat printers**": 57 mm thermal paper, 384 dots wide, often sold with a cat
face and driven by phone apps like Fun Print. Most of them share the "51 78" protocol.

| Status | Bluetooth name |
|---|---|
| ✅ Tested | `MX10` (sold as "mini thermal printer C9") |
| 🤞 Should work, same protocol in the original app | `MX05`–`MX13`, `GT01`, `GT02`, `PD01`, `MINI PRINTER` |
| ❌ Different protocol | `MXW01` and other `22 21` models, `YINTIBAO`, `PAPERGO` |

The web app lists every nearby device under **Otra impresora**. The CLI takes `-name GT01`.
Tried another model? Open an issue and say how it went.

## Printer notes

| | |
|---|---|
| 🔌 One connection at a time | The web app, the CLI and the phone app block each other. Close the others |
| 💤 Auto power off | It sleeps when idle. Turn it on before printing |
| 📄 Blank paper | The roll is upside down: the thermal side must face the print head |
| 🍏 iPhone | Safari has no Web Bluetooth. The Bluefy browser works |

## Develop

```sh
bun install
bun run dev      # http://localhost:5173 (Web Bluetooth needs localhost or HTTPS)
bun run check    # protocol bytes vs. literal hex from the original app
bun run build    # static site in dist/
```

CI (`.github/workflows/ci.yml`) runs the web check and build and the Go tests on every push and PR.
Nothing is published until you push a tag:

| Tag | Publishes |
|---|---|
| `web/v0.1.0` | The web app to [mxprint.gecm.dev](https://mxprint.gecm.dev) and mxprint.surge.sh (needs the `SURGE_TOKEN` repo secret) |
| `cli/v0.1.0` | CLI binaries for every platform to GitHub Releases |

```sh
git tag web/v0.1.0 && git push origin web/v0.1.0
```

The CLI lives in [`cli/`](cli/README.md) (Go). `src/lib/protocol.js` and `cli/protocol.go`
implement the same protocol and are tested against the same byte vectors.

## Protocol

Reverse engineered from the Fun Print Android app for interoperability. Every packet:

```
51 78 | CMD | 00 | LEN | 00 | DATA | CRC8(DATA) | FF        CRC-8: poly 0x07, init 0
```

| CMD | Meaning | DATA |
|---|---|---|
| `A1` | Feed paper | lines, 2 bytes little-endian |
| `A2` | One bitmap row | 48 bytes = 384 dots, LSB is the leftmost dot, 1 = black |
| `A3` | Get status | `00` |
| `A4` | Quality | `0x30 + q` |
| `A6` | Lattice start / end | fixed 11 bytes |
| `AF` | Energy (heat) | 2 bytes little-endian |
| `BD` | Speed | 1 byte |
| `BE` | Mode | `00` image |
| `F2` | Density | `01 NN` |

A job is: density, status, quality, lattice start, energy, image mode, speed, one `A2` per row,
speed, feed ×2, lattice end, status ×2.

What matters on the MX10:

- **BLE**: write to characteristic `ae01` (write-without-response only), notifications on `ae02`.
- **Pacing**: 50-byte writes with a short pause after each (the app pauses 30 ms; without any pause the printer only feeds paper). The CLI pauses 10 ms.
- **Flow control**: the printer notifies `5178ae0101001070ff` (pause) and `5178ae0101000000ff` (resume).
- **Darkness**: `F2` alone does nothing visible, so both tools set `F2 = darkness` and `AF = 6000 + darkness × 70`.
- **Tail**: the app feeds 48 lines twice after the image, 12 mm of blank paper. The CLI takes `-feed`
  and sends that many lines in two feeds, 42 by default.
- **Anti-clone check**: some firmware sends `51 78 D6` with a 10-byte challenge and expects an
  HMAC-SHA256 answer (see `signResponse`). The tested MX10 never asked.

## License

[MIT](LICENSE)
