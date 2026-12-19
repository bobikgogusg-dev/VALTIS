package anchor

import (
	"bytes"
	"crypto/ecdh"
	"math/rand"
	"testing"
	"time"
)

func TestAnchorDeterminismAndBatteryMode(t *testing.T) {
	runTrace := func(batterySaver bool) ([]byte, float64, []time.Duration) {
		rng := rand.New(rand.NewSource(42))
		srvStatic, err := generateX25519Key(rng)
		if err != nil {
			t.Fatal(err)
		}

		hs, msg1, err := BuildClientMsg1(rng, 42, srvStatic.PublicKey().Bytes(), 1700000000, batterySaver)
		if err != nil {
			t.Fatal(err)
		}
		ticket := [8]byte{1, 2, 3, 4, 5, 6, 7, 8}
		msg2, srvSess, err := RespondServerMsg2(rng, srvStatic, msg1, 1700000002, ticket)
		if err != nil {
			t.Fatal(err)
		}
		cliSess, err := FinishClientHandshake(hs, msg2, 42, 0.06, batterySaver)
		if err != nil {
			t.Fatal(err)
		}
		if cliSess.SessionTicket() != ticket || srvSess.SessionTicket() != ticket {
			t.Fatal("session ticket mismatch")
		}

		var out bytes.Buffer
		out.Write(msg1)
		out.Write(msg2)

		for i := 0; i < 30; i++ {
			payload := bytes.Repeat([]byte{byte(i + 5)}, 200)
			wire, err := cliSess.SealFrame(FrameData, payload)
			if err != nil {
				t.Fatal(err)
			}
			ft, plain, err := srvSess.OpenFrame(wire)
			if err != nil || ft != FrameData || !bytes.Equal(plain, payload) {
				t.Fatalf("roundtrip failed at %d: ft=%d err=%v", i, ft, err)
			}
			out.Write(wire)
		}

		// MOBIKE-like migration test
		migWire, err := cliSess.BuildMigrateRequest(987654321)
		if err != nil {
			t.Fatal(err)
		}
		gotChallenge, err := srvSess.VerifyMigrateRequest(migWire)
		if err != nil || gotChallenge != 987654321 {
			t.Fatalf("migration verify failed: %d %v", gotChallenge, err)
		}
		out.Write(migWire)

		kas := make([]time.Duration, 10)
		for i := range kas {
			kas[i] = cliSess.NextKeepAlive()
		}
		return out.Bytes(), cliSess.OverheadRatio(), kas
	}

	t1, ov1, ka1 := runTrace(false)
	t2, _, ka2 := runTrace(false)
	if !bytes.Equal(t1, t2) {
		t.Fatal("determinism failed: ANCHOR seed=42 traces differ")
	}
	if ov1 > 0.06+1e-9 {
		t.Fatalf("normal mode overhead %.4f exceeded 0.06", ov1)
	}
	allSame := true
	for i := range ka1 {
		if ka1[i] != ka2[i] {
			t.Fatal("keep-alive schedule not deterministic")
		}
		if ka1[i] < 22*time.Second || ka1[i] > 58*time.Second {
			t.Fatalf("keep-alive out of [22s..58s]: %v", ka1[i])
		}
		if i > 0 && ka1[i] != ka1[0] {
			allSame = false
		}
	}
	if allSame {
		t.Fatal("keep-alive intervals are fixed (heartbeat artifact violation)")
	}

	// Battery mode (<20%): 0% shaping overhead and [55s..115s] keep-alive
	_, ovBat, kaBat := runTrace(true)
	if ovBat != 0 {
		t.Fatalf("battery mode must disable shaping (0%%), got %.4f", ovBat)
	}
	for _, d := range kaBat {
		if d < 55*time.Second || d > 115*time.Second {
			t.Fatalf("battery keep-alive out of [55s..115s]: %v", d)
		}
	}
}

func TestAnchorInvalidMessagesAndTamper(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	srvStatic, _ := ecdh.X25519().GenerateKey(rng)
	ticket := [8]byte{9, 9, 9, 9, 9, 9, 9, 9}

	if _, _, err := RespondServerMsg2(rng, srvStatic, []byte("short"), 1700000000, ticket); err == nil {
		t.Fatal("expected error for short msg1")
	}
	hs, msg1, err := BuildClientMsg1(rng, 7, srvStatic.PublicKey().Bytes(), 1700000000, false)
	if err != nil {
		t.Fatal(err)
	}
	// Expired timestamp must reject
	if _, _, err := RespondServerMsg2(rng, srvStatic, msg1, 1700099999, ticket); err == nil {
		t.Fatal("expected error for expired timestamp")
	}
	msg2, srvSess, err := RespondServerMsg2(rng, srvStatic, msg1, 1700000000, ticket)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupted msg2 must fail FinishClientHandshake
	badMsg2 := append([]byte(nil), msg2...)
	badMsg2[len(badMsg2)-1] ^= 0xFF
	if _, err := FinishClientHandshake(hs, badMsg2, 7, 0.06, false); err == nil {
		t.Fatal("expected error on tampered msg2")
	}
	if _, _, err := srvSess.OpenFrame([]byte{1, 2, 3}); err == nil {
		t.Fatal("expected error on truncated frame")
	}
	// Oversized payload and bad migrate frame checks
	if _, err := srvSess.SealFrame(FrameData, make([]byte, 20000)); err == nil {
		t.Fatal("expected error on oversized payload")
	}
	if _, err := srvSess.VerifyMigrateRequest([]byte{1, 2, 3}); err == nil {
		t.Fatal("expected error on bad migrate frame")
	}
	if _, err := FinishClientHandshake(hs, []byte{1, 2}, 7, 0.06, false); err == nil {
		t.Fatal("expected error on short msg2")
	}
	// State machine invalid outcome and error paths
	sm := NewStateMachine()
	if _, err := sm.Step(OutcomeError, "bad cfg"); err != nil || sm.Current() != StateFailed {
		t.Fatalf("expected FAILED, got %s %v", sm.Current(), err)
	}
	if _, err := sm.Step(OutcomeMigrate, ""); err == nil {
		t.Fatal("expected unsupported outcome error in FAILED")
	}
}
