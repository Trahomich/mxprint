# Printing over the network

The printer only has Bluetooth, so everything reaches it through one machine that sits next to it.
Three programs live here, each also settable with environment variables of the same name:

| Program | Does | Needs Bluetooth |
|---|---|---|
| `mxprintd` | Takes text or an image over HTTP and hands each job to `mxprint`, one at a time. Serves the same printer to AI agents as MCP tools. | yes |
| `mxkeep` | Connects every two minutes with a status request, so the printer does not fall asleep. | yes |
| `mxprint-mcp` | MCP server over stdio for agents that cannot reach `mxprintd` at `/mcp`. Forwards to `mxprintd`. | no |

## Run by hand

```sh
cd server && go build -o ~/.local/bin ./cmd/...   # needs Go 1.27
mxkeep &                                          # keeps the printer awake, Ctrl-C stops it
MXPRINTD_TOKEN=secret mxprintd                    # listens on http://127.0.0.1:8080
```

Print with a form (a `text` field, or an `image` file field) or with JSON:

```sh
curl -H 'Authorization: Bearer secret' -d 'text=Hello' http://127.0.0.1:8080/print
curl -H 'Authorization: Bearer secret' -F image=@logo.png -F dither=false http://127.0.0.1:8080/print
curl -H 'Authorization: Bearer secret' -H 'Content-Type: application/json' \
  -d '{"text":"Hello\nworld","size":24,"bold":true}' http://127.0.0.1:8080/print
```

Every option of `mxprint` can be sent along: `size`, `bold`, `align`, `rotate`, `scale`, `dither`,
`brightness`, `darkness`, `feed`. A missing option keeps the `mxprint` default.

| Request | Answer |
|---|---|
| `GET /healthz` | Counters: `jobs`, `ok`, `failed`, `last_at`, `last_error`. No token needed |
| `POST /print` | `200 {"ok":true,"output":"printed"}` |
| bad job or bad option | `400` with the reason |
| printer busy for over four minutes | `429` |
| `mxprint` fails | `502` with what `mxprint` said, for example `MX10 not found` |

Jobs run one at a time. The printer does not take a connection right after losing one, so a job
that follows another is tried up to three more times, eight seconds apart.

## MCP

Three tools: `print_text` (only `text` is required), `print_image` (one of `path`, `url` or
`base64`) and `printer_status`.

Over HTTP, for agents that speak streamable HTTP:

```text
http://127.0.0.1:8080/mcp      header: Authorization: Bearer secret
```

Over stdio, for the others:

```json
{
  "mcpServers": {
    "mxprint": {
      "command": "mxprint-mcp",
      "env": {"MXPRINT_URL": "http://127.0.0.1:8080", "MXPRINT_TOKEN": "secret"}
    }
  }
}
```

## Docker

`docker-compose.yml` in the root of the repository runs `mxprintd` and `mxkeep` on a Linux machine
with Bluetooth. The containers reach the host's Bluetooth (BlueZ) through the system bus socket, so
BlueZ has to run on the host. They cannot work in Docker Desktop on macOS or Windows, which does not
pass Bluetooth into containers.

```sh
systemctl status bluetooth; bluetoothctl power on   # on the host
cp .env.example .env                                # set MXPRINTD_TOKEN
docker compose up -d --build
```

Both containers run as root, because BlueZ only talks to root and to the `bluetooth` group.

### Host without Bluetooth: `deploy/`

[`deploy/`](../deploy/) runs everything in containers, BlueZ included, so the host needs only
Docker, a Bluetooth adapter and a user in the `docker` group. The BlueZ container is privileged and
uses the host's network namespace; the pinger and the print service reach it through a shared
D-Bus volume.

```sh
deploy/build.sh user@host              # build the binaries, copy deploy/ to ~/mxprint on the host
cd ~/mxprint && cp .env.example .env   # there: set MXPRINTD_TOKEN
docker compose up -d --build
```

The adapter has to receive Bluetooth LE advertisements, and the printer sends them only while it
is on. A counterfeit CSR dongle (the kernel log says `Unbranded CSR clone detected`) is enough:
scanning, connecting and printing were tested with one.

Such a dongle has one weakness. When a connection to the printer drops half-way, the kernel can hit
a bug in its Bluetooth stack and kill `bluetoothd`; after that every scan is refused
(`hci0: Opcode 0x200b failed: -16` in the kernel log) until the adapter is switched off and on
again. The BlueZ container does that by itself: it restarts when `bluetoothd` dies, starts with a
power cycle, and a watchdog power-cycles the adapter when the kernel log shows two refused scans in
two minutes. The pinger and the print service recover on their own.

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `MXPRINTD_LISTEN` | `127.0.0.1:8080` | Where `mxprintd` listens. `0.0.0.0:8080` opens it to the network |
| `MXPRINTD_TOKEN` | empty | Secret for `Authorization: Bearer ...`. Empty means no auth |
| `MXPRINT_BIN` | `mxprint` | The `mxprint` binary |
| `MXPRINTD_PRINTER` | empty | Bluetooth name of the printer, empty for the `mxprint` default |
| `MXPRINTD_CHUNK` | `0` | Bytes per write for jobs that set no `chunk`. `0` keeps mxprint's 50. The compose files set 223: BlueZ makes one packet of a write, and a Bluetooth 4.0 dongle sends 27 bytes of a packet at a time, so this fills its packets exactly (2.2 against 1.5 KB/s on a CSR clone) |
| `MXPRINTD_DELAY` | empty | Pause after each write for jobs that set no `delay`, such as `10ms`. Empty keeps mxprint's 10 ms. The compose files set `1ms`: BlueZ takes writes into buffers before they go over the air, and letting them run ahead smooths out the link's stumbles. mxprint waits for the printer for as long as the job can take to arrive (1 s per KB), so nothing is cut off |
| `MXPRINT_URL`, `MXPRINT_TOKEN` | `http://127.0.0.1:8080`, empty | Where `mxprint-mcp` finds the service |
| `MXKEEP_NAME` | `MX10` | Bluetooth name of the printer |
| `MXKEEP_EVERY` | `2m` | Pause between pings. The printer falls asleep a few minutes after its last contact |
| `MXKEEP_RETRY` | `45s` | Pause between scans while the printer is not seen |
| `MXKEEP_BLIND` | `30m` | Scan this long for the printer, then exit so a supervisor restarts it |
