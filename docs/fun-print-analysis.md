# Fun Print (com.fun.mxw) - reverse engineering notes

Source: `~/Downloads/fun-print-8-11-24.xapk`, unpacked in `/tmp/funprint/`.

## What the app is

- A uni-app (DCloud) app: the UI and most logic are JavaScript in
  `assets/apps/__UNI__573AE67/www/app-service.js` (18 MB, minified webpack).
- Native Android plugins (Java, decompiled with jadx into `/tmp/funprint/jadx2`):
  - `com.xyz.yintibao.*` ("ImageProcess"): turns an image into printer bytes (OpenCV dithering).
  - `com.wtx.ytbbleplugin.*` ("Ytbbluetooth"): BLE writing with flow control.
- Bundled ad SDKs: AdMob, AppLovin, ByteDance Pangle (plus Android ad ID permissions).
- Talks to Chinese servers: `*.yintb.com`, `*.yintibao.com`, `*.ocrmath.com`, `friendai.cloud`,
  `amap.com` (location), `dcloud.io` stats.
- Android permissions include precise location, camera, microphone, phone state, ad ID.
  BLE scanning on old Android needs location, the rest is not needed to print.

## Printer families

`get_printer_model(bleName)` maps the Bluetooth name to a family. Main ones:

| Family | Command prefix | Example names |
|---|---|---|
| Classic "cat printer" (V5G etc.) | `51 78` | MX05..MX13, GT01, GT02, PD01, MINI PRINTER |
| V5X | `22 21` | names in `V5X_LIST` (server-provided, not seen). MXW01 has its own sign function |
| Others (V6, V7, V8, V10, DCK `55 AA`) | various | YINTIBAO, PAPERGO, JX400R... |

The name lists `V5G_LIST` / `V5X_LIST` live in `globalData.get_ble_lists` (partly server-provided).

## BLE connection (ble.js)

- Scan, connect, list all services, pick the first characteristic with `write && !read`
  for writing and the first with `notify || indicate` for notifications.
  UUIDs are not hardcoded in the APK. Web Bluetooth must declare them up front, so they must be
  read from the real printer (commonly `0xAE30`/`0xAE01`/`0xAE02` on this family, unverified).
- After enabling notify it sends `5178A30001000000FF` (get status).
- Some models raise MTU to 82+; otherwise writes are chunked to 20 bytes.

## Packet format (51 78 family)

```
51 78 | CMD | 00 | LEN | 00 | DATA (LEN bytes) | CRC8(DATA) | FF
```
CRC8 = polynomial 0x07, init 0 (table in app-service.js and `ConvertUtils.calcCrc8`).

| CMD | Meaning | DATA |
|---|---|---|
| A1 | feed paper | 2 bytes little-endian lines (0x0030 = 48) |
| A2 | one bitmap line | 48 bytes for 384 px (1 bit/pixel, LSB = leftmost pixel, 1 = black) |
| A3 | get status | 00 |
| A4 | quality | 0x31..0x35 |
| A6 | lattice start/end | fixed 11 bytes (see V5g.java) |
| A8 | device info | 00 |
| AF | energy (darkness) | 2 bytes little-endian, e.g. 12000 |
| BD | speed | 1 byte |
| BE | mode | 00 image, 01 text |
| F2 | density (some models) | `01 NN` |

Print job built by `V5g.getPrintData`:
quality(A4) -> lattice start(A6) -> energy(AF) -> mode(BE 00) -> speed(BD) ->
one A2 per image row -> speed -> feed(A1) x paperNum -> lattice end(A6) -> status(A3).

Width: 384 px on 203 dpi 2-inch models (576 on MX03 / 300 dpi models).

## Flow control

The printer can notify `51 78 AE ...` to pause/resume. `V5gCMD.flowControl()` and the
`FlowWrite*` classes in the BLE plugin pace the writes. A web client must honor this or long prints may garble.

## 22 21 family

Encoder is also in `OpencvUtilsWXModule.java` (`2221A9...` print request, `2221A8...` line data,
around lines 2084-2510) and JS `models/printer/v5x_print.js`. Not documented yet.

## Anti-clone check (some newer firmware)

- Printer notifies `51 78 D6 ...` with a 10-byte challenge.
- App answers `5178D6 00 20 00 <32 bytes> CRC FF` where
  `answer = HMAC-SHA256(key="9062a7d93f72be92067af127cf445e89", msg=hex(challenge XOR [129,217,163,7,68,52,65,250,146,52]))`
  CryptoJS `HmacSHA256(string, string)`: key and msg are both UTF-8 text (msg = uppercase hex string). See module `c2e7` in app-service.js.
- MXW01 variant: `get_sign_cmd_for_mxw01`, same idea with a time-based key, sends `2221B3...`.
- Fully reproducible in a browser with `crypto.subtle`.

## Feasibility

- Web app: Web Bluetooth works in Chrome / Edge on macOS, Windows, Linux, ChromeOS and Android.
  Not in Safari or any iOS browser (Bluefy is a workaround on iPhone).
- Mobile: the same web app (PWA) covers Android. iPhone needs a native app
  (Capacitor or Swift + CoreBluetooth) or the Bluefy browser.
- Open-source projects already implement this protocol (search "cat printer web bluetooth").
