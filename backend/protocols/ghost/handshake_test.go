package ghost

import (
	"bytes"
	"crypto/ecdh"
	"encoding/base64"
	"math/rand"
	"testing"
)

func deterministicReader(seed int64) *rand.Rand {
	return rand.New(rand.NewSource(seed))
}

func TestGhostDeterminismSeed42(t *testing.T) {
	runTrace := func() []byte {
		rng := deterministicReader(42)
		serverStatic, err := generateX25519Key(rng)
		if err != nil {
			t.Fatal(err)
		}
		serverEph, err := generateX25519Key(rng)
		if err != nil {
			t.Fatal(err)
		}
		psk := []byte("0123456789abcdef0123456789abcdef")

		hello, helloWire, err := BuildClientHello(rng, psk, "www.microsoft.com", 1700000000)
		if err != nil {
			t.Fatal(err)
		}
		parsedPub, ok := ParseClientHello(helloWire, psk, "www.microsoft.com", 1700000005)
		if !ok || !bytes.Equal(parsedPub, hello.ClientPriv.PublicKey().Bytes()) {
			t.Fatal("ParseClientHello failed")
		}

		clientSess, err := NewClientSession(
			hello.ClientPriv,
			serverStatic.PublicKey().Bytes(),
			serverEph.PublicKey().Bytes(),
			psk,
			42,
			0.12,
			1380,
			false,
		)
		if err != nil {
			t.Fatal(err)
		}
		serverSess, err := NewServerSession(
			serverStatic,
			serverEph,
			parsedPub,
			psk,
			42,
			0.12,
			1380,
			false,
		)
		if err != nil {
			t.Fatal(err)
		}

		var transcript bytes.Buffer
		transcript.Write(helloWire)
		for i := 0; i < 40; i++ {
			payload := bytes.Repeat([]byte{byte(i + 1)}, 128+(i%5)*64)
			wire, err := clientSess.SealFrame(FrameData, uint16(i+1), payload)
			if err != nil {
				t.Fatalf("SealFrame %d: %v", i, err)
			}
			ft, sid, out, err := serverSess.OpenFrame(wire)
			if err != nil {
				t.Fatalf("OpenFrame %d: %v", i, err)
			}
			if ft != FrameData || sid != uint16(i+1) || !bytes.Equal(out, payload) {
				t.Fatalf("frame mismatch at %d", i)
			}
			transcript.Write(wire)
			if i == 19 {
				if err := clientSess.Ratchet(); err != nil {
					t.Fatal(err)
				}
				if err := serverSess.Ratchet(); err != nil {
					t.Fatal(err)
				}
			}
		}

		if ratio := clientSess.Shaper().OverheadRatio(); ratio > MaxPaddingBudget+1e-9 {
			t.Fatalf("padding overhead %.4f exceeded budget %.2f", ratio, MaxPaddingBudget)
		}
		return transcript.Bytes()
	}

	trace1 := runTrace()
	trace2 := runTrace()
	if !bytes.Equal(trace1, trace2) {
		t.Fatalf("determinism failure: two runs with seed=42 produced different wire transcripts (%d vs %d bytes)", len(trace1), len(trace2))
	}
}

func TestGhostAESGCMAndJitterAndInvalidAuth(t *testing.T) {
	rng := deterministicReader(99)
	sStatic, _ := ecdh.X25519().GenerateKey(rng)
	sEph, _ := ecdh.X25519().GenerateKey(rng)
	psk := []byte("abcdef0123456789abcdef0123456789")

	hello, wire, err := BuildClientHello(rng, psk, "www.cloudflare.com", 1700001000)
	if err != nil {
		t.Fatal(err)
	}
	// Wrong donor or expired timestamp must fail camouflage check
	if _, ok := ParseClientHello(wire, psk, "evil.example.com", 1700001000); ok {
		t.Fatal("expected ParseClientHello failure for wrong donor")
	}
	if _, ok := ParseClientHello(wire, psk, "www.cloudflare.com", 1700009999); ok {
		t.Fatal("expected ParseClientHello failure for expired timestamp")
	}
	if _, ok := ParseClientHello(wire[:10], psk, "www.cloudflare.com", 1700001000); ok {
		t.Fatal("expected ParseClientHello failure for short wire")
	}

	cSess, err := NewClientSession(hello.ClientPriv, sStatic.PublicKey().Bytes(), sEph.PublicKey().Bytes(), psk, 99, 0.10, 1380, true)
	if err != nil {
		t.Fatal(err)
	}
	sSess, err := NewServerSession(sStatic, sEph, hello.ClientPriv.PublicKey().Bytes(), psk, 99, 0.10, 1380, true)
	if err != nil {
		t.Fatal(err)
	}

	frame, err := cSess.SealFrame(FrameChainInner, 7, []byte("inner-cascade-capsule"))
	if err != nil {
		t.Fatal(err)
	}
	ft, sid, out, err := sSess.OpenFrame(frame)
	if err != nil || ft != FrameChainInner || sid != 7 || string(out) != "inner-cascade-capsule" {
		t.Fatalf("AES-GCM roundtrip failed: ft=%d sid=%d out=%q err=%v", ft, sid, string(out), err)
	}
	// Tampered ciphertext must fail authentication
	frame[len(frame)-1] ^= 0xFF
	if _, _, _, err := sSess.OpenFrame(frame); err == nil {
		t.Fatal("expected AEAD failure on tampered frame")
	}
	if _, _, _, err := sSess.OpenFrame([]byte{1, 2, 3}); err == nil {
		t.Fatal("expected error on truncated frame")
	}

	// Jitter bounds & rotation threshold
	if us := cSess.Shaper().SampleJitterMicros(0); us < 100 || us > 14000 {
		t.Fatalf("jitter out of range: %d us", us)
	}
	if us := cSess.Shaper().SampleJitterMicros(12); us != 0 {
		t.Fatalf("expected 0 jitter when queue depth > 8, got %d", us)
	}
	if cSess.Shaper().RotationByteThreshold() < 64<<20 {
		t.Fatalf("unexpected rotation threshold %d", cSess.Shaper().RotationByteThreshold())
	}
	donor := SelectSNIDonor([]string{"a.com", "b.com"}, 42, 1)
	if donor != "a.com" && donor != "b.com" {
		t.Fatalf("unexpected donor %q", donor)
	}
	if SelectSNIDonor(nil, 42, 0) == "" {
		t.Fatal("expected fallback donor")
	}

	// Base64 key helper sanity
	pubB64 := base64.RawURLEncoding.EncodeToString(sStatic.PublicKey().Bytes())
	cfg := Config{Server: "127.0.0.1", PublicKey: pubB64, PSK: base64.RawURLEncoding.EncodeToString(psk), Seed: 42, BudgetPadding: 0.10}
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatalf("NormalizeAndValidate failed: %v", err)
	}
}
