// "51 78" thermal printer protocol (MX10 and friends), reverse engineered from Fun Print.
// Packet: 51 78 CMD 00 LEN 00 DATA... CRC8(DATA) FF

export const WIDTH = 384; // dots per line on 2-inch 203 dpi models

// CRC-8, polynomial 0x07, init 0 (same table as the original app).
const CRC_TABLE = new Uint8Array(256).map((_, n) => {
  let c = n;
  for (let i = 0; i < 8; i++) c = c & 0x80 ? ((c << 1) ^ 0x07) & 0xff : (c << 1) & 0xff;
  return c;
});

export function crc8(bytes) {
  let c = 0;
  for (const b of bytes) c = CRC_TABLE[(c ^ b) & 0xff];
  return c;
}

export function packet(cmd, data) {
  return [0x51, 0x78, cmd, 0x00, data.length & 0xff, data.length >> 8, ...data, crc8(data), 0xff];
}

const le16 = (n) => [n & 0xff, (n >> 8) & 0xff];

export const cmd = {
  status: () => packet(0xa3, [0x00]),
  density: (d) => packet(0xf2, [0x01, d]), // 0..200, sent first for MX06-like models (MX10 included)
  quality: (q) => packet(0xa4, [0x30 + q]), // q = 1..5
  latticeStart: () => packet(0xa6, [0xaa, 0x55, 0x17, 0x38, 0x44, 0x5f, 0x5f, 0x5f, 0x44, 0x38, 0x2c]),
  latticeEnd: () => packet(0xa6, [0xaa, 0x55, 0x17, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x17]),
  energy: (e) => packet(0xaf, le16(e)), // darkness, the app uses 10000..20000
  imageMode: () => packet(0xbe, [0x00]),
  speed: (s) => packet(0xbd, [s]),
  feed: (lines) => packet(0xa1, le16(lines)),
  line: (rowBits) => packet(0xa2, rowBits), // 48 bytes for 384 dots
};

// bits: Uint8Array of WIDTH*height, 1 = black. Leftmost dot goes in the lowest bit.
export function packRow(bits, y, width = WIDTH) {
  const row = new Array(width / 8).fill(0);
  for (let x = 0; x < width; x++) if (bits[y * width + x]) row[x >> 3] |= 1 << (x & 7);
  return row;
}

// Same sequence as V5g.getPrintData + the JS wrapper in the original app (opencv.js hex()).
// MX10 is mapped to MX06 there: density F2 first, quality 4, energy 10000 image / 15000 text.
export function buildJob(bits, height, { density = 180, energy = 10000, speed = 10, quality = 4, feedLines = 48 } = {}) {
  const out = [
    ...cmd.density(density),
    ...cmd.status(),
    ...cmd.quality(quality),
    ...cmd.latticeStart(),
    ...cmd.energy(energy),
    ...cmd.imageMode(),
    ...cmd.speed(speed),
  ];
  for (let y = 0; y < height; y++) out.push(...cmd.line(packRow(bits, y)));
  out.push(...cmd.speed(speed), ...cmd.feed(feedLines), ...cmd.feed(feedLines), ...cmd.latticeEnd(), ...cmd.status(), ...cmd.status());
  return Uint8Array.from(out);
}

// Anti-clone check: printer sends 51 78 D6 ... with a 10-byte challenge, we answer with an HMAC.
const SIGN_KEY = "9062a7d93f72be92067af127cf445e89";
const SIGN_XOR = [129, 217, 163, 7, 68, 52, 65, 250, 146, 52];
const hex = (bytes) => [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("").toUpperCase();

export async function signResponse(challenge) {
  const msg = hex(challenge.map((b, i) => b ^ SIGN_XOR[i]));
  const enc = new TextEncoder();
  const key = await crypto.subtle.importKey("raw", enc.encode(SIGN_KEY), { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  const mac = new Uint8Array(await crypto.subtle.sign("HMAC", key, enc.encode(msg)));
  // The app turns the uppercase hex string of the MAC back into 32 bytes.
  return Uint8Array.from(packet(0xd6, [...mac]));
}

// Flow control notifications from the printer.
export const FLOW_PAUSE = "5178ae0101001070ff";
export const FLOW_RESUME = "5178ae0101000000ff";
export { hex };
