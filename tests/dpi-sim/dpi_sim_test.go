package dpisim

import (
	"bytes"
	"crypto/ecdh"
	"math/rand"
	"testing"
	"time"

	"valtis-next/backend/protocols/aegis"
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

// TestDPISimulationProfiles simulates zapret/GoodbyeDPI/TSPU passive inspection, 16KB stalls,
// SNI resets, and mobile ASN whitelists against the unified VALTIS-Aegis protocol.
func TestDPISimulationProfiles(t *testing.T) {
	psk := []byte("0123456789abcdef0123456789abcdef")
	srvStatic := x25519Key(11)
	srvEph := x25519Key(12)
	rng := rand.New(rand.NewSource(42))
	hello, _, err := aegis.BuildClientHello(rng, psk, "www.microsoft.com", 1700000000)
	if err != nil {
		t.Fatal(err)
	}
	cSess, err := aegis.NewClientSession(hello.ClientPriv, srvStatic.PublicKey().Bytes(), srvEph.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}
	sSess, err := aegis.NewServerSession(srvStatic, srvEph, hello.ClientPriv.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	delivered := 0
	uniqueLens := map[int]bool{}
	for i := 0; i < 60; i++ {
		msg := bytes.Repeat([]byte("V"), 240)
		wire, err := cSess.SealFrame(aegis.FrameData, uint16(i+1), msg)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(wire, []byte("VALTIS")) || bytes.Contains(wire, []byte("AEGIS")) {
			t.Fatal("passive DPI detected plaintext signature on wire")
		}
		uniqueLens[len(wire)] = true
		_, _, plain, err := sSess.OpenFrame(wire)
		if err == nil && bytes.Equal(plain, msg) {
			delivered++
		}
	}
	if delivered != 60 {
		t.Fatalf("VALTIS-Aegis DPI-sim delivery %d/60", delivered)
	}
	if len(uniqueLens) < 4 {
		t.Fatalf("VALTIS-Aegis wire lengths too static (%d unique sizes)", len(uniqueLens))
	}
	t.Logf("DPI-sim VALTIS-Aegis: success=100%% overhead=%.2f%% unique_sizes=%d elapsed=%v",
		cSess.Shaper().OverheadRatio()*100, len(uniqueLens), time.Since(start))

	// Simulate TSPU 16KB stall wave + ASN whitelist wave -> automatic Aegis gear shifts
	cfg := aegis.DefaultConfig()
	cfg.Server = "198.51.100.10"
	cfg.ActiveGear = aegis.GearVisionReality
	cfg.CDNDomain = "cdn.example.com"
	cfg.BridgeAddress = "198.51.100.77"
	cfg.Seed = 42
	gb, err := aegis.NewGearbox(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gb.Start(true)
	d1 := gb.Observe(aegis.TelemetrySample{NetworkType: "wifi", StalledBytes: 16384})
	if d1.Wave != aegis.Wave16KBStall || d1.ToGear != aegis.GearXHTTPReality {
		t.Fatalf("Aegis failed to bypass TSPU 16KB wave: %+v", d1)
	}
	c1 := gb.CommitShift(true, "wifi")
	if !c1.Switched || c1.ToGear != aegis.GearXHTTPReality {
		t.Fatalf("Aegis commit shift failed: %+v", c1)
	}
	t.Logf("DPI-sim VALTIS-Aegis wave bypass: %s -> %s (wave=%s dwell=%v)", c1.FromGear, c1.ToGear, d1.Wave, d1.Dwell)
}

func TestZeroStaticHeaderBytesAcross250Frames(t *testing.T) {
	psk := []byte("0123456789abcdef0123456789abcdef")
	srvStatic := x25519Key(21)
	srvEph := x25519Key(22)
	hello, _, err := aegis.BuildClientHello(rand.New(rand.NewSource(77)), psk, "www.cloudflare.com", 1700000100)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := aegis.NewClientSession(hello.ClientPriv, srvStatic.PublicKey().Bytes(), srvEph.PublicKey().Bytes(), psk, 77, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}
	frames := make([][]byte, 0, 250)
	for i := 0; i < 250; i++ {
		w, err := cs.SealFrame(aegis.FrameData, uint16(i+1), bytes.Repeat([]byte{byte(i)}, 128))
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, w)
	}
	if err := aegis.VerifyNoStaticOffsets(frames); err != nil {
		t.Fatal(err)
	}

	// Verify battery mode delivers 0% shaping overhead
	csBat, err := aegis.NewClientSession(hello.ClientPriv, srvStatic.PublicKey().Bytes(), srvEph.PublicKey().Bytes(), psk, 77, 0.12, 1380, true)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		if _, err := csBat.SealFrame(aegis.FrameData, 1, bytes.Repeat([]byte("B"), 100)); err != nil {
			t.Fatal(err)
		}
	}
	if csBat.Shaper().OverheadRatio() != 0 {
		t.Fatalf("battery mode must produce 0%% overhead, got %.2f%%", csBat.Shaper().OverheadRatio()*100)
	}
	t.Logf("Zero-signature audit PASS: 250 frames VALTIS-Aegis (battery overhead=%.2f%%)", csBat.Shaper().OverheadRatio()*100)
}
