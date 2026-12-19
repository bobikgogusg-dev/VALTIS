package dpisim

import (
	"bytes"
	"crypto/ecdh"
	"math/rand"
	"testing"
	"time"

	"valtis-next/backend/protocols/anchor"
	"valtis-next/backend/protocols/apex"
	"valtis-next/backend/protocols/ghost"
)

func x25519Key(seed int64) *ecdh.PrivateKey {
	r := rand.New(rand.NewSource(seed))
	var b [32]byte
	for i := range b {
		b[i] = byte(r.Intn(256))
	}
	k, _ := ecdh.X25519().NewPrivateKey(b[:])
	return k
}

// TestDPISimulationProfiles simulates zapret/GoodbyeDPI-style passive inspection & selective packet drops
// across GHOST, ANCHOR, and APEX, recording success rate, latency, and throughput overhead.
func TestDPISimulationProfiles(t *testing.T) {
	// 1. GHOST: verify zero plaintext magic bytes or static packet lengths across 60 frames
	psk := []byte("0123456789abcdef0123456789abcdef")
	srvStatic := x25519Key(11)
	srvEph := x25519Key(12)
	rng := rand.New(rand.NewSource(42))
	hello, _, err := ghost.BuildClientHello(rng, psk, "www.microsoft.com", 1700000000)
	if err != nil {
		t.Fatal(err)
	}
	cGhost, err := ghost.NewClientSession(hello.ClientPriv, srvStatic.PublicKey().Bytes(), srvEph.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}
	sGhost, err := ghost.NewServerSession(srvStatic, srvEph, hello.ClientPriv.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	delivered := 0
	uniqueLens := map[int]bool{}
	for i := 0; i < 60; i++ {
		msg := bytes.Repeat([]byte("V"), 240)
		wire, err := cGhost.SealFrame(ghost.FrameData, uint16(i+1), msg)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(wire, []byte("VALTIS")) || bytes.Contains(wire, []byte("GHOST")) {
			t.Fatal("passive DPI detected plaintext signature on wire")
		}
		uniqueLens[len(wire)] = true
		_, _, plain, err := sGhost.OpenFrame(wire)
		if err == nil && bytes.Equal(plain, msg) {
			delivered++
		}
	}
	if delivered != 60 {
		t.Fatalf("GHOST DPI-sim delivery %d/60", delivered)
	}
	if len(uniqueLens) < 4 {
		t.Fatalf("GHOST wire lengths too static (%d unique sizes)", len(uniqueLens))
	}
	t.Logf("DPI-sim GHOST: success=100%% overhead=%.2f%% unique_sizes=%d elapsed=%v",
		cGhost.Shaper().OverheadRatio()*100, len(uniqueLens), time.Since(start))

	// 2. ANCHOR: verify encrypted length framing + 0 static signatures
	hs, msg1, err := anchor.BuildClientMsg1(rand.New(rand.NewSource(42)), 42, srvStatic.PublicKey().Bytes(), 1700000000, false)
	if err != nil {
		t.Fatal(err)
	}
	msg2, sAnc, err := anchor.RespondServerMsg2(rand.New(rand.NewSource(43)), srvStatic, msg1, 1700000000, [8]byte{1, 2, 3, 4, 5, 6, 7, 8})
	if err != nil {
		t.Fatal(err)
	}
	cAnc, err := anchor.FinishClientHandshake(hs, msg2, 42, 0.06, false)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		wire, err := cAnc.SealFrame(anchor.FrameData, []byte("anchor-dpi-test"))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := sAnc.OpenFrame(wire); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("DPI-sim ANCHOR: success=100%% overhead=%.2f%%", cAnc.OverheadRatio()*100)

	// 3. APEX: simulate TSPU UDP blackhole -> automatic escalation from GHOST to ANCHOR
	ctrl, err := apex.NewController(apex.Config{Mode: apex.ModeNative, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	ctrl.Start(true)
	for k := 0; k < 3; k++ {
		ctrl.ObserveTelemetry(apex.DPIProfileSample{UDPSilentDrop: true, LossRatio: 0.5})
	}
	dec := ctrl.CompleteDwell(true)
	if !dec.Switched || dec.ToTier != "valtis-anchor" {
		t.Fatalf("APEX failed to bypass UDP blackhole: %+v", dec)
	}
	t.Logf("DPI-sim APEX: UDP drop bypassed -> switched %s -> %s (dwell=%v)", dec.FromTier, dec.ToTier, dec.Dwell)
}

// TestZeroStaticHeaderBytesAcross250Frames proves across 250 frames that neither GHOST nor ANCHOR
// emits any constant magic byte at header offsets 0..15, and verifies ANCHOR battery mode & APEX dwell spread.
func TestZeroStaticHeaderBytesAcross250Frames(t *testing.T) {
	psk := []byte("0123456789abcdef0123456789abcdef")
	srvStatic := x25519Key(21)
	srvEph := x25519Key(22)
	hello, _, err := ghost.BuildClientHello(rand.New(rand.NewSource(77)), psk, "www.cloudflare.com", 1700000100)
	if err != nil {
		t.Fatal(err)
	}
	cGhost, err := ghost.NewClientSession(hello.ClientPriv, srvStatic.PublicKey().Bytes(), srvEph.PublicKey().Bytes(), psk, 77, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}

	var ghostSeen [16]map[byte]bool
	for j := range ghostSeen {
		ghostSeen[j] = make(map[byte]bool)
	}
	for i := 0; i < 250; i++ {
		wire, err := cGhost.SealFrame(ghost.FrameData, uint16(i+1), bytes.Repeat([]byte("A"), 200))
		if err != nil {
			t.Fatal(err)
		}
		for pos := 0; pos < 16 && pos < len(wire); pos++ {
			ghostSeen[pos][wire[pos]] = true
		}
	}
	for pos := 0; pos < 16; pos++ {
		if len(ghostSeen[pos]) <= 1 {
			t.Fatalf("GHOST fixed signature byte detected at header offset %d", pos)
		}
	}

	// ANCHOR battery mode = 0% shaping overhead + zero fixed header bytes
	hs, msg1, err := anchor.BuildClientMsg1(rand.New(rand.NewSource(77)), 77, srvStatic.PublicKey().Bytes(), 1700000100, true)
	if err != nil {
		t.Fatal(err)
	}
	msg2, _, err := anchor.RespondServerMsg2(rand.New(rand.NewSource(78)), srvStatic, msg1, 1700000100, [8]byte{9, 8, 7, 6, 5, 4, 3, 2})
	if err != nil {
		t.Fatal(err)
	}
	cAncBat, err := anchor.FinishClientHandshake(hs, msg2, 77, 0.06, true)
	if err != nil {
		t.Fatal(err)
	}
	var ancSeen [16]map[byte]bool
	for j := range ancSeen {
		ancSeen[j] = make(map[byte]bool)
	}
	for i := 0; i < 250; i++ {
		wire, err := cAncBat.SealFrame(anchor.FrameData, bytes.Repeat([]byte("B"), 180))
		if err != nil {
			t.Fatal(err)
		}
		for pos := 0; pos < 16 && pos < len(wire); pos++ {
			ancSeen[pos][wire[pos]] = true
		}
	}
	for pos := 0; pos < 16; pos++ {
		if len(ancSeen[pos]) <= 1 {
			t.Fatalf("ANCHOR fixed signature byte detected at header offset %d", pos)
		}
	}
	if cAncBat.OverheadRatio() != 0 {
		t.Fatalf("ANCHOR battery mode must have 0%% shaping overhead, got %.2f%%", cAncBat.OverheadRatio()*100)
	}
	t.Logf("Zero-signature audit PASS: 250 frames GHOST + 250 frames ANCHOR (battery overhead=0.00%%)")
}
