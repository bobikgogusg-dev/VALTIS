package genup

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"io"
	"math/rand"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter/outbound"
	M "github.com/sagernet/sing/common/metadata"
)

func deterministicRNG(seed int64) *rand.Rand {
	return rand.New(rand.NewSource(seed))
}

func testKeyPair(t *testing.T, seed int64) (*ecdh.PrivateKey, string, []byte, string) {
	t.Helper()
	rng := deterministicRNG(seed)
	priv, err := GenerateX25519Key(rng)
	if err != nil {
		t.Fatal(err)
	}
	psk := []byte("0123456789abcdef0123456789abcdef")
	return priv, base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), psk, base64.RawURLEncoding.EncodeToString(psk)
}

func TestGenUpConfigValidationAndURIRoundtrip(t *testing.T) {
	_, pubB64, _, pskB64 := testKeyPair(t, 42)
	cfg := Config{
		Server:        "eu-exit.example.com",
		ServerPort:    443,
		PublicKey:     pubB64,
		PSK:           pskB64,
		SNIDonors:     []string{"www.microsoft.com", "www.cloudflare.com"},
		Profile:       "adaptive",
		Transport:     TransportAuto,
		Seed:          42,
		BudgetPadding: 0.12,
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatalf("NormalizeAndValidate failed: %v", err)
	}

	// Compact base64 URI roundtrip
	uri, err := cfg.EncodeURI("Warsaw GenUp #1")
	if err != nil {
		t.Fatalf("EncodeURI failed: %v", err)
	}
	parsed, name, err := ParseURI(uri)
	if err != nil {
		t.Fatalf("ParseURI compact failed: %v", err)
	}
	if name != "Warsaw GenUp #1" || parsed.Server != cfg.Server || parsed.Seed != 42 {
		t.Fatalf("compact roundtrip mismatch: name=%q cfg=%+v", name, parsed)
	}

	// Query-style URI roundtrip (including valtis-genup:// alias)
	qURI := "valtis-genup://" + pskB64 + "@1.2.3.4:8443?pk=" + pubB64 + "&sni=a.com,b.com&profile=dtls&transport=tcp&seed=99&budget=0.10#DE%20Fast"
	qCfg, qName, err := ParseURI(qURI)
	if err != nil {
		t.Fatalf("ParseURI query failed: %v", err)
	}
	if qName != "DE Fast" || qCfg.Server != "1.2.3.4" || qCfg.ServerPort != 8443 || qCfg.Profile != "dtls" || qCfg.Transport != TransportTCP || qCfg.Seed != 99 {
		t.Fatalf("query parse mismatch: name=%q cfg=%+v", qName, qCfg)
	}

	// Validation error paths
	for _, bad := range []Config{
		{PublicKey: pubB64, PSK: pskB64},
		{Server: "1.1.1.1", PublicKey: "bad", PSK: pskB64},
		{Server: "1.1.1.1", PublicKey: pubB64, PSK: "bad"},
		{Server: "1.1.1.1", PublicKey: pubB64, PSK: pskB64, Profile: "unknown"},
		{Server: "1.1.1.1", PublicKey: pubB64, PSK: pskB64, Transport: "quic"},
		{Server: "1.1.1.1", PublicKey: pubB64, PSK: pskB64, BudgetPadding: -0.1},
		{Server: "1.1.1.1", PublicKey: pubB64, PSK: pskB64, BudgetPadding: 0.25},
		{Server: "1.1.1.1", PublicKey: pubB64, PSK: pskB64, MTU: 200},
	} {
		if err := bad.NormalizeAndValidate(); err == nil {
			t.Fatalf("expected validation error for %+v", bad)
		}
	}
	if _, _, err := ParseURI("http://example.com"); err == nil {
		t.Fatal("expected error for unsupported scheme")
	}
}

func TestGenUpStateMachineCompleteness(t *testing.T) {
	// Every (state, outcome) pair must be handled without error (Invariant #3).
	for _, st := range AllStates() {
		for _, out := range AllOutcomes() {
			sm := NewStateMachine()
			sm.current = st
			next, err := sm.Step(out, "exhaustive")
			if err != nil {
				t.Fatalf("unhandled FSM pair (%s, %s): %v", st, out, err)
			}
			if next == "" {
				t.Fatalf("empty next state for (%s, %s)", st, out)
			}
		}
	}
	sm := NewStateMachine()
	if _, err := sm.Step(Outcome("INVALID"), "bad"); err == nil {
		t.Fatal("expected error on invalid outcome")
	}
	if len(sm.History()) != 0 {
		t.Fatalf("expected empty history after failed transition, got %d", len(sm.History()))
	}
}

func TestGenUpDeterminismSeed42AndZeroStaticHeaderBytes(t *testing.T) {
	runTrace := func() ([]byte, [][]byte) {
		rng := deterministicRNG(42)
		serverPriv, err := GenerateX25519Key(rng)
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

		cSess, err := NewClientSession(hello.ClientPriv, serverPriv.PublicKey().Bytes(), psk, 42, 0.12, 1380, "adaptive")
		if err != nil {
			t.Fatal(err)
		}
		sSess, err := NewServerSession(serverPriv, parsedPub, psk, 42, 0.12, 1380, "adaptive")
		if err != nil {
			t.Fatal(err)
		}

		var transcript bytes.Buffer
		transcript.Write(helloWire)
		frames := make([][]byte, 0, 250)
		for i := 0; i < 250; i++ {
			payload := bytes.Repeat([]byte{byte(i + 1)}, 128+(i%5)*48)
			wire, err := cSess.SealFrame(FrameData, uint16(i+1), payload)
			if err != nil {
				t.Fatalf("SealFrame %d: %v", i, err)
			}
			ft, sid, out, err := sSess.OpenFrame(wire)
			if err != nil {
				t.Fatalf("OpenFrame %d: %v", i, err)
			}
			if ft != FrameData || sid != uint16(i+1) || !bytes.Equal(out, payload) {
				t.Fatalf("frame roundtrip mismatch at %d", i)
			}
			frames = append(frames, wire)
			transcript.Write(wire)

			// Exercise live Chameleon format mutation + PFS ratchet deterministically
			if i == 80 {
				if err := cSess.MutateFormat(); err != nil {
					t.Fatal(err)
				}
				if err := sSess.MutateFormat(); err != nil {
					t.Fatal(err)
				}
			}
			if i == 160 {
				if err := cSess.Ratchet(); err != nil {
					t.Fatal(err)
				}
				if err := sSess.Ratchet(); err != nil {
					t.Fatal(err)
				}
			}
		}

		if ratio := cSess.Shaper().OverheadRatio(); ratio > MaxPaddingBudget+1e-9 {
			t.Fatalf("GenUp overhead %.4f exceeded max %.2f", ratio, MaxPaddingBudget)
		}
		// High-entropy encrypted wire payload check (UPGen requirement)
		ent := ShannonEntropy(transcript.Bytes())
		if ent < 7.8 {
			t.Fatalf("GenUp wire Shannon entropy %.3f < 7.8 bits/byte", ent)
		}
		return transcript.Bytes(), frames
	}

	trace1, frames1 := runTrace()
	trace2, _ := runTrace()
	if !bytes.Equal(trace1, trace2) {
		t.Fatalf("determinism failure: seed=42 produced diverging transcripts (%d vs %d bytes)", len(trace1), len(trace2))
	}

	// Zero static bytes across all 16 leading wire offsets across 250 frames (Invariant #4).
	for off := 0; off < 16; off++ {
		first := frames1[0][off]
		allSame := true
		for _, f := range frames1[1:] {
			if f[off] != first {
				allSame = false
				break
			}
		}
		if allSame {
			t.Fatalf("GenUp static header byte 0x%02x detected at offset %d across 250 frames", first, off)
		}
	}
}

func TestGenUpAdaptiveTransportAndFallbackLadder(t *testing.T) {
	ac := NewAdaptiveController(TransportAuto, 2, nil)
	if ac.ActiveTransport() != TransportUDP || ac.ActiveProtocol() != "valtis-genup" {
		t.Fatalf("unexpected initial state: tr=%s proto=%s", ac.ActiveTransport(), ac.ActiveProtocol())
	}

	// Drop 1: observe
	act, tr, proto := ac.RecordDrop()
	if act != "observe" || tr != TransportUDP || proto != "valtis-genup" {
		t.Fatalf("expected observe, got %s %s %s", act, tr, proto)
	}
	// Drop 2: mutate Chameleon format first
	act, tr, proto = ac.RecordDrop()
	if act != "mutate_format" || ac.MutationGen() != 1 || tr != TransportUDP || proto != "valtis-genup" {
		t.Fatalf("expected mutate_format, got %s gen=%d %s %s", act, ac.MutationGen(), tr, proto)
	}
	// Drops 3-4: UDP -> TCP
	ac.RecordDrop()
	act, tr, _ = ac.RecordDrop()
	if act != "rotate_transport" || tr != TransportTCP {
		t.Fatalf("expected TCP rotation, got %s %s", act, tr)
	}
	// Drops 5-6: TCP -> TLS
	ac.RecordDrop()
	act, tr, _ = ac.RecordDrop()
	if act != "rotate_transport" || tr != TransportTLS {
		t.Fatalf("expected TLS rotation, got %s %s", act, tr)
	}
	// Walk entire fallback ladder: valtis-ghost -> valtis-anchor -> valtis-apex -> cascade -> exhausted
	wantProtos := []string{"valtis-ghost", "valtis-anchor", "valtis-apex", "cascade"}
	for _, want := range wantProtos {
		ac.RecordDrop()
		act, _, proto = ac.RecordDrop()
		if act != "fallback_protocol" || proto != want {
			t.Fatalf("expected fallback %s, got %s %s", want, act, proto)
		}
	}
	ac.RecordDrop()
	act, _, _ = ac.RecordDrop()
	if act != "exhausted" {
		t.Fatalf("expected exhausted at end of ladder, got %s", act)
	}
	ac.RecordSuccess()
}

func TestGenUpActiveProbingAndOutboundDial(t *testing.T) {
	serverPriv, pubB64, psk, pskB64 := testKeyPair(t, 123)

	// 1. Mock SNI donor echoing HTTP 200 banner to unauthorized active probes
	donorLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer donorLn.Close()
	go func() {
		for {
			c, err := donorLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 128)
				_, _ = conn.Read(buf)
				_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nServer: donor-cdn\r\n\r\n"))
			}(c)
		}
	}()

	// 2. Mock GenUp server using HandleProbingConnection
	srvLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srvLn.Close()
	authCh := make(chan []byte, 2)
	go func() {
		for {
			c, err := srvLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = HandleProbingConnection(conn, psk, "www.microsoft.com", donorLn.Addr().String(), time.Now().UTC().Unix(), func(ac net.Conn, clientPub []byte) error {
					authCh <- clientPub
					return nil
				})
			}(c)
		}
	}()

	// 3. Unauthorized active probe gets SNI donor response cleanly
	probeConn, err := net.DialTimeout("tcp", srvLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = probeConn.Write([]byte("GET / HTTP/1.1\r\nHost: www.microsoft.com\r\n\r\n"))
	resp, _ := io.ReadAll(probeConn)
	_ = probeConn.Close()
	if !strings.Contains(string(resp), "Server: donor-cdn") {
		t.Fatalf("active probe was not camouflaged as donor: %q", string(resp))
	}

	// 4. Authorized sing-box CustomOutbound dials and authenticates cleanly
	reg := outbound.NewRegistry()
	RegisterOutbound(reg)
	host, portStr, _ := net.SplitHostPort(srvLn.Addr().String())
	var port uint16
	for _, ch := range portStr {
		port = port*10 + uint16(ch-'0')
	}
	ob, err := NewOutbound(context.Background(), nil, nil, "genup-out", Config{
		Server:     host,
		ServerPort: port,
		PublicKey:  pubB64,
		PSK:        pskB64,
		SNIDonors:  []string{"www.microsoft.com"},
		Transport:  TransportTCP,
		Seed:       42,
	})
	if err != nil {
		t.Fatalf("NewOutbound failed: %v", err)
	}
	genOb := ob.(*Outbound)
	if genOb.Type() != TypeName || genOb.Tag() != "genup-out" || len(genOb.Network()) != 2 {
		t.Fatalf("unexpected outbound metadata: %s %s %v", genOb.Type(), genOb.Tag(), genOb.Network())
	}

	conn, err := genOb.DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("DialContext failed: %v", err)
	}
	defer conn.Close()

	select {
	case clientPub := <-authCh:
		if len(clientPub) != 32 {
			t.Fatalf("unexpected client pubkey len %d", len(clientPub))
		}
		if _, err := NewServerSession(serverPriv, clientPub, psk, 42, 0.12, 1380, "adaptive"); err != nil {
			t.Fatalf("server session derivation failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for GenUp server authentication")
	}

	if genOb.State() != StateActive {
		t.Fatalf("expected StateActive after DialContext, got %s", genOb.State())
	}
	pc, err := genOb.ListenPacket(context.Background(), M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("ListenPacket failed: %v", err)
	}
	_ = pc.Close()

	// Exercise jitter bounds & tamper rejection
	rng := deterministicRNG(77)
	h, _, _ := BuildClientHello(rng, psk, "www.microsoft.com", 1700000000)
	cSess, _ := NewClientSession(h.ClientPriv, serverPriv.PublicKey().Bytes(), psk, 77, 0.10, 1380, "adaptive")
	sSess, _ := NewServerSession(serverPriv, h.ClientPriv.PublicKey().Bytes(), psk, 77, 0.10, 1380, "adaptive")
	if us := cSess.Shaper().SampleJitterMicros(0); us < 100 || us > 14000 {
		t.Fatalf("jitter out of range: %d", us)
	}
	if us := cSess.Shaper().SampleJitterMicros(10); us != 0 {
		t.Fatalf("expected 0 jitter under congestion, got %d", us)
	}
	frame, _ := cSess.SealFrame(FrameProbe, 3, []byte("probe-ok"))
	frame[len(frame)-1] ^= 0xFF
	if _, _, _, err := sSess.OpenFrame(frame); err == nil {
		t.Fatal("expected AEAD failure on tampered GenUp frame")
	}
	if _, _, _, err := sSess.OpenFrame([]byte{1, 2}); err == nil {
		t.Fatal("expected error on truncated GenUp frame")
	}
	// Edge-case coverage for helper & error paths
	if SelectSNIDonor(nil, 42, 0, 1) == "" || ShannonEntropy(nil) != 0 {
		t.Fatal("unexpected helper fallback")
	}
	if _, ok := ParseClientHello(make([]byte, 48), psk, "wrong.donor", 1700000000); ok {
		t.Fatal("expected ParseClientHello rejection for invalid tag")
	}
	if _, ok := ParseClientHello([]byte{1, 2, 3}, psk, "www.microsoft.com", 1700000000); ok {
		t.Fatal("expected ParseClientHello rejection for short wire")
	}
	if _, _, err := BuildClientHello(rng, []byte("short"), "a.com", 1); err == nil {
		t.Fatal("expected error for short PSK")
	}
	if _, err := NewClientSession(h.ClientPriv, []byte("bad"), psk, 1, 0.1, 1380, "adaptive"); err == nil {
		t.Fatal("expected error for invalid server pubkey")
	}
	if _, err := NewServerSession(serverPriv, []byte("bad"), psk, 1, 0.1, 1380, "adaptive"); err == nil {
		t.Fatal("expected error for invalid client pubkey")
	}
	if _, err := NewClientSession(h.ClientPriv, serverPriv.PublicKey().Bytes(), []byte("short"), 1, 0.1, 1380, "adaptive"); err == nil {
		t.Fatal("expected error for short PSK in session")
	}
	if _, err := cSess.SealFrame(FrameData, 1, make([]byte, 70000)); err == nil {
		t.Fatal("expected error for >65535 payload")
	}
	if genOb.Dependencies() != nil || genOb.Config().Server != host || genOb.Adaptive() == nil {
		t.Fatal("unexpected outbound accessor state")
	}
	// Auto transport order coverage
	autoOb, err := NewOutbound(context.Background(), nil, nil, "genup-auto", Config{
		Server:             host,
		ServerPort:         port,
		PublicKey:          pubB64,
		PSK:                pskB64,
		Transport:          TransportAuto,
		HandshakeTimeoutMs: 500,
	})
	if err != nil {
		t.Fatalf("auto outbound failed: %v", err)
	}
	ao := autoOb.(*Outbound)
	if len(ao.transportOrder()) != 3 {
		t.Fatalf("expected 3 transports in auto order, got %v", ao.transportOrder())
	}
	// Dial failure path (unreachable port) cleanly transitions state machine
	badOb, _ := NewOutbound(context.Background(), nil, nil, "genup-bad", Config{
		Server:             "127.0.0.1",
		ServerPort:         1,
		PublicKey:          pubB64,
		PSK:                pskB64,
		Transport:          TransportTCP,
		HandshakeTimeoutMs: 150,
	})
	if _, err := badOb.(*Outbound).DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443")); err == nil {
		t.Fatal("expected dial error on closed port")
	}

	// Exercise UDP transport dial + TLS fallback error path + UPGen static-run & tiny-packet padding
	udpLn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udpLn.Close()
	uHost, uPortStr, _ := net.SplitHostPort(udpLn.LocalAddr().String())
	var uPort uint16
	for _, ch := range uPortStr {
		uPort = uPort*10 + uint16(ch-'0')
	}
	udpOb, _ := NewOutbound(context.Background(), nil, nil, "genup-udp", Config{
		Server:             uHost,
		ServerPort:         uPort,
		PublicKey:          pubB64,
		PSK:                pskB64,
		Transport:          TransportUDP,
		HandshakeTimeoutMs: 500,
	})
	uConn, err := udpOb.(*Outbound).DialContext(context.Background(), "udp", M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("UDP DialContext failed: %v", err)
	}
	_ = uConn.Close()

	// Exercise TLS dial path against plain TCP listener (fails TLS handshake cleanly)
	tlsOb, _ := NewOutbound(context.Background(), nil, nil, "genup-tls", Config{
		Server:             host,
		ServerPort:         port,
		PublicKey:          pubB64,
		PSK:                pskB64,
		Transport:          TransportTLS,
		HandshakeTimeoutMs: 250,
	})
	if _, err := tlsOb.(*Outbound).DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443")); err == nil {
		t.Fatal("expected TLS handshake failure against non-TLS mock listener")
	}

	// Exercise UPGenShaper branches: budget=0, tiny <64B frames, and constant-size static runs
	zeroShaper := NewUPGenShaper(42, 0, 1380, "https")
	if zeroShaper.SamplePadding(32) != 0 || zeroShaper.SampleJitterMicros(0) != 0 || zeroShaper.OverheadRatio() != 0 {
		t.Fatal("expected zero shaping when budget=0")
	}
	staticShaper := NewUPGenShaper(42, 0.12, 1380, "adaptive")
	var paddedCount int
	for i := 0; i < 30; i++ {
		sz := 256
		if i < 3 {
			sz = 24
		}
		if staticShaper.SamplePadding(sz) > 0 {
			paddedCount++
		}
	}
	if paddedCount == 0 || staticShaper.OverheadRatio() > 0.1201 {
		t.Fatalf("expected bounded static-run padding, got count=%d overhead=%.4f", paddedCount, staticShaper.OverheadRatio())
	}
}
