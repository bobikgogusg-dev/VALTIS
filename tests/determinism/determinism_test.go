package determinism

import (
	"bytes"
	"crypto/ecdh"
	"fmt"
	"math/rand"
	"testing"

	"valtis-next/backend/protocols/anchor"
	"valtis-next/backend/protocols/apex"
	"valtis-next/backend/protocols/ghost"
)

func genKey(r *rand.Rand) *ecdh.PrivateKey {
	var raw [32]byte
	for i := range raw {
		raw[i] = byte(r.Intn(256))
	}
	k, _ := ecdh.X25519().NewPrivateKey(raw[:])
	return k
}

func TestAllProtocolsDeterministicSeed42(t *testing.T) {
	// GHOST determinism x2
	ghostRun := func() []byte {
		r := rand.New(rand.NewSource(42))
		sStatic, sEph := genKey(r), genKey(r)
		psk := []byte("0123456789abcdef0123456789abcdef")
		h, hw, err := ghost.BuildClientHello(r, psk, "www.microsoft.com", 1700000000)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := ghost.NewClientSession(h.ClientPriv, sStatic.PublicKey().Bytes(), sEph.PublicKey().Bytes(), psk, 42, 0.10, 1380, false)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		out.Write(hw)
		for i := 0; i < 20; i++ {
			w, err := cs.SealFrame(ghost.FrameData, uint16(i+1), []byte("determinism-payload"))
			if err != nil {
				t.Fatal(err)
			}
			out.Write(w)
		}
		return out.Bytes()
	}
	if !bytes.Equal(ghostRun(), ghostRun()) {
		t.Fatal("GHOST determinism diff non-empty for seed=42")
	}

	// ANCHOR determinism x2
	anchorRun := func() []byte {
		r := rand.New(rand.NewSource(42))
		sStatic := genKey(r)
		hs, m1, err := anchor.BuildClientMsg1(r, 42, sStatic.PublicKey().Bytes(), 1700000000, false)
		if err != nil {
			t.Fatal(err)
		}
		m2, _, err := anchor.RespondServerMsg2(r, sStatic, m1, 1700000000, [8]byte{1, 2, 3, 4, 5, 6, 7, 8})
		if err != nil {
			t.Fatal(err)
		}
		cs, err := anchor.FinishClientHandshake(hs, m2, 42, 0.06, false)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		out.Write(m1)
		out.Write(m2)
		for i := 0; i < 20; i++ {
			w, err := cs.SealFrame(anchor.FrameData, []byte("determinism-payload"))
			if err != nil {
				t.Fatal(err)
			}
			out.Write(w)
		}
		return out.Bytes()
	}
	if !bytes.Equal(anchorRun(), anchorRun()) {
		t.Fatal("ANCHOR determinism diff non-empty for seed=42")
	}

	// APEX determinism x2
	apexRun := func() string {
		ctrl, _ := apex.NewController(apex.Config{Mode: apex.ModeNative, Seed: 42})
		ctrl.Start(true)
		var buf bytes.Buffer
		for i := 0; i < 3; i++ {
			d := ctrl.ObserveTelemetry(apex.DPIProfileSample{UDPSilentDrop: true, TCPRstObserved: true})
			fmt.Fprintf(&buf, "%s|%s|%v|%x\n", d.State, d.ToTier, d.Dwell, d.ProbeWire)
		}
		sw := ctrl.CompleteDwell(true)
		fmt.Fprintf(&buf, "final:%s->%s:%v\n", sw.FromTier, sw.ToTier, sw.Switched)
		return buf.String()
	}
	if apexRun() != apexRun() {
		t.Fatal("APEX determinism diff non-empty for seed=42")
	}
}
