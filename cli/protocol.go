package main

// "51 78" thermal printer protocol (MX10 and friends). Go port of src/lib/protocol.js,
// see the Protocol section in the root README. Packet: 51 78 CMD 00 LEN 00 DATA... CRC8(DATA) FF

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"strings"
)

const Width = 384 // dots per line on 2-inch 203 dpi models

var crcTable = func() (t [256]byte) {
	for n := range 256 {
		c := byte(n)
		for range 8 {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x07
			} else {
				c <<= 1
			}
		}
		t[n] = c
	}
	return
}()

func crc8(data []byte) (c byte) {
	for _, b := range data {
		c = crcTable[c^b]
	}
	return
}

func packet(cmd byte, data ...byte) []byte {
	p := []byte{0x51, 0x78, cmd, 0x00, byte(len(data)), byte(len(data) >> 8)}
	p = append(p, data...)
	return append(p, crc8(data), 0xff)
}

func le16(n int) []byte { return []byte{byte(n), byte(n >> 8)} }

func cmdStatus() []byte        { return packet(0xa3, 0x00) }
func cmdDensity(d int) []byte  { return packet(0xf2, 0x01, byte(d)) } // 0..200
func cmdQuality(q int) []byte  { return packet(0xa4, byte(0x30+q)) }
func cmdEnergy(e int) []byte   { return packet(0xaf, le16(e)...) }
func cmdImageMode() []byte     { return packet(0xbe, 0x00) }
func cmdSpeed(s int) []byte    { return packet(0xbd, byte(s)) }
func cmdFeed(lines int) []byte { return packet(0xa1, le16(lines)...) }
func cmdLatticeStart() []byte {
	return packet(0xa6, 0xaa, 0x55, 0x17, 0x38, 0x44, 0x5f, 0x5f, 0x5f, 0x44, 0x38, 0x2c)
}
func cmdLatticeEnd() []byte {
	return packet(0xa6, 0xaa, 0x55, 0x17, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x17)
}

// bits: Width*height, 1 = black. Leftmost dot goes in the lowest bit.
func packRow(bits []byte, y int) []byte {
	row := make([]byte, Width/8)
	for x := range Width {
		if bits[y*Width+x] != 0 {
			row[x>>3] |= 1 << (x & 7)
		}
	}
	return row
}

// darkness 0..200 drives density (F2) and energy (AF), like the web app: the MX10 ignores F2 alone.
// feed is the number of blank lines after the image, split in two feeds like the app (8 lines = 1 mm).
func buildJob(bits []byte, height, darkness, feed int) []byte {
	energy := 6000 + darkness*70
	var out []byte
	for _, p := range [][]byte{cmdDensity(darkness), cmdStatus(), cmdQuality(4), cmdLatticeStart(), cmdEnergy(energy), cmdImageMode(), cmdSpeed(10)} {
		out = append(out, p...)
	}
	for y := range height {
		out = append(out, packet(0xa2, packRow(bits, y)...)...)
	}
	for _, p := range [][]byte{cmdSpeed(10), cmdFeed(feed / 2), cmdFeed(feed - feed/2), cmdLatticeEnd(), cmdStatus(), cmdStatus()} {
		out = append(out, p...)
	}
	return out
}

// Anti-clone check: the printer sends 51 78 D6 with a 10-byte challenge at offset 6.
var signXor = []byte{129, 217, 163, 7, 68, 52, 65, 250, 146, 52}

func signResponse(challenge []byte) []byte {
	x := make([]byte, len(challenge))
	for i, b := range challenge {
		x[i] = b ^ signXor[i]
	}
	// The app runs CryptoJS HmacSHA256 on text: uppercase hex message, ASCII key.
	m := hmac.New(sha256.New, []byte("9062a7d93f72be92067af127cf445e89"))
	m.Write([]byte(strings.ToUpper(fmt.Sprintf("%x", x))))
	return packet(0xd6, m.Sum(nil)...)
}

const (
	flowPause  = "5178ae0101001070ff"
	flowResume = "5178ae0101000000ff"
)
