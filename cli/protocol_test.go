package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

// Literal hex strings copied from the original app, same vectors as src/lib/check.mjs.
func TestPackets(t *testing.T) {
	cases := map[string][]byte{
		"5178A30001000000FF":                     cmdStatus(),
		"5178A10002003000F9FF":                   cmdFeed(48),
		"5178A4000100348CFF":                     cmdQuality(4),
		"5178AF0002001027A2FF":                   cmdEnergy(10000),
		"5178BD0001000A36FF":                     cmdSpeed(10),
		"5178BE0001000000FF":                     cmdImageMode(),
		"5178A6000B00AA551738445F5F5F44382CA1FF": cmdLatticeStart(),
		"5178A6000B00AA5517000000000000001711FF": cmdLatticeEnd(),
	}
	for want, got := range cases {
		if h := strings.ToUpper(fmt.Sprintf("%x", got)); h != want {
			t.Errorf("got %s want %s", h, want)
		}
	}
}

func TestJob(t *testing.T) {
	bits := make([]byte, Width)
	bits[0] = 1 // leftmost dot -> bit 0 of the first byte
	job := fmt.Sprintf("%X", buildJob(bits, 1, 180, 96))
	if !strings.HasPrefix(job, "5178F200020001B4") {
		t.Errorf("density must lead the job: %s", job[:20])
	}
	i := strings.Index(job, "5178A2003000")
	if job[i+12:i+14] != "01" {
		t.Errorf("bit order: %s", job[i:i+20])
	}
}

// The tail is two feeds of half the lines: the app's default (48 + 48) stays byte-identical.
func TestFeed(t *testing.T) {
	bits := make([]byte, Width)
	for _, c := range []struct {
		feed   int
		packet string
	}{{96, "5178A10002003000F9FF"}, {42, "5178A1000200150016FF"}, {22, "5178A10002000B0097FF"}, {12, "5178A100020006007EFF"}} {
		job := fmt.Sprintf("%X", buildJob(bits, 1, 130, c.feed))
		if !strings.Contains(job, c.packet+c.packet) {
			t.Errorf("feed %d: tail %s not found in ...%s", c.feed, c.packet, job[max(0, len(job)-120):])
		}
	}
}

func TestSign(t *testing.T) {
	ch := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	msg := ""
	for i, b := range ch {
		msg += fmt.Sprintf("%02X", b^signXor[i])
	}
	m := hmac.New(sha256.New, []byte("9062a7d93f72be92067af127cf445e89"))
	m.Write([]byte(msg))
	if got := signResponse(ch)[6:38]; string(got) != string(m.Sum(nil)) {
		t.Errorf("sign mismatch")
	}
}
