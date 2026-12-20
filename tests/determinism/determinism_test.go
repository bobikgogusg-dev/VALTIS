package determinism

import (
	"bytes"
	"crypto/ecdh"
	"fmt"
	"math/rand"
	"testing"

	"valtis-next/backend/protocols/aegis"
)

func genKey(r *rand.Rand) *ecdh.PrivateKey {
	var raw [32]byte
	for i := range raw {
		raw[i] = byte(r.Intn(256))
	}
	k, _ := ecdh.X25519().NewPrivateKey(raw[:])
	return k
}

func TestAegisDeterministicSeed42(t *testing.T) {
	// 1. VALTIS-Aegis wire handshake + 20 shaped frames determinism x2
	wireRun := func() []byte {
		r := rand.New(rand.NewSource(42))
		sStatic, sEph := genKey(r), genKey(r)
		psk := []byte("0123456789abcdef0123456789abcdef")
		h, hw, err := aegis.BuildClientHello(r, psk, "www.microsoft.com", 1700000000)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := aegis.NewClientSession(h.ClientPriv, sStatic.PublicKey().Bytes(), sEph.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		out.Write(hw)
		for i := 0; i < 20; i++ {
			w, err := cs.SealFrame(aegis.FrameData, uint16(i+1), []byte("determinism-payload"))
			if err != nil {
				t.Fatal(err)
			}
			out.Write(w)
		}
		return out.Bytes()
	}
	if !bytes.Equal(wireRun(), wireRun()) {
		t.Fatal("VALTIS-Aegis wire determinism diff non-empty for seed=42")
	}

	// 2. VALTIS-Aegis adaptive wave gearbox determinism x2
	gearboxRun := func() string {
		cfg := aegis.DefaultConfig()
		cfg.Server = "198.51.100.10"
		cfg.ActiveGear = aegis.GearVisionReality
		cfg.Seed = 42
		gb, err := aegis.NewGearbox(cfg)
		if err != nil {
			t.Fatal(err)
		}
		gb.Start(true)
		var buf bytes.Buffer
		d1 := gb.Observe(aegis.TelemetrySample{NetworkType: "wifi", StalledBytes: 16384})
		fmt.Fprintf(&buf, "%s|%s|%s|%v|%x\n", d1.State, d1.Wave, d1.ToGear, d1.Dwell, d1.ProbeNonce)
		c1 := gb.CommitShift(true, "wifi")
		fmt.Fprintf(&buf, "commit:%s->%s:%v\n", c1.FromGear, c1.ToGear, c1.Switched)
		d2 := gb.Observe(aegis.TelemetrySample{NetworkType: "wifi", TLSHandshakeReset: true})
		fmt.Fprintf(&buf, "%s|%s|%s|%s|%v|%x\n", d2.State, d2.Wave, d2.ToGear, d2.SNIDonor, d2.Dwell, d2.ProbeNonce)
		return buf.String()
	}
	if gearboxRun() != gearboxRun() {
		t.Fatal("VALTIS-Aegis gearbox determinism diff non-empty for seed=42")
	}
}
