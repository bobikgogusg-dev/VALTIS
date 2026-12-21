package aegis

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	crand "crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"math/rand"
	"net"
	"strings"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

func testKey(seed int64) *ecdh.PrivateKey {
	r := rand.New(rand.NewSource(seed))
	var b [32]byte
	for i := range b {
		b[i] = byte(r.Intn(256))
	}
	k, _ := ecdh.X25519().NewPrivateKey(b[:])
	return k
}

func TestConfigURIRoundTripAndValidation(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Name = "EU Warsaw Aegis"
	cfg.Server = "198.51.100.44"
	cfg.UUID = "11111111-2222-3333-4444-555555555555"
	cfg.PublicKey = "testPublicKey1234567890123456789012345678901"
	cfg.ShortID = "a1b2c3d4"
	cfg.CDNDomain = "cdn.example.com"
	cfg.BridgeAddress = "198.51.100.99"

	uri, err := EncodeURI(cfg)
	if err != nil {
		t.Fatalf("EncodeURI failed: %v", err)
	}
	if !strings.HasPrefix(uri, URIScheme) {
		t.Fatalf("expected %s prefix, got %q", URIScheme, uri)
	}

	parsed, err := ParseURI(uri)
	if err != nil {
		t.Fatalf("ParseURI(bundle) failed: %v", err)
	}
	if parsed.Server != cfg.Server || parsed.UUID != cfg.UUID || parsed.CDNDomain != cfg.CDNDomain || parsed.BridgeAddress != cfg.BridgeAddress {
		t.Fatalf("bundle roundtrip mismatch: got %+v", parsed)
	}

	// Authority-style URI
	authURI := "valtis-aegis://11111111-2222-3333-4444-555555555555@198.51.100.55:443?sni=www.apple.com&pbk=abc123&sid=0102&gear=anytls-pad&cdn_host=edge.example.com&bridge=198.51.100.88#Aegis-Direct"
	p2, err := ParseURI(authURI)
	if err != nil {
		t.Fatalf("ParseURI(authority) failed: %v", err)
	}
	if p2.ActiveGear != GearAnyTLSPad || p2.SNI != "www.apple.com" || p2.CDNDomain != "edge.example.com" || p2.BridgeAddress != "198.51.100.88" {
		t.Fatalf("authority parse mismatch: %+v", p2)
	}

	// Invalid configs rejected
	bad := DefaultConfig()
	if err := bad.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for empty server")
	}
	bad.Server = "198.51.100.1"
	bad.PaddingBudget = 0.50
	if err := bad.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for excessive padding budget")
	}
}

func TestCustomFeaturesCreationValidationAndApplication(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Server = "198.51.100.44"
	cfg.CustomFeatures = append(cfg.CustomFeatures,
		CustomFeature{
			ID:       "custom-cdn-header",
			Name:     "Custom API Header",
			Category: FeatureCategoryHeader,
			Enabled:  true,
			Params:   map[string]any{"X-Client-Build": "chrome-134"},
		},
		CustomFeature{
			ID:       "custom-xmux-tight",
			Name:     "Tight Anti-ML Churn",
			Category: FeatureCategoryXMux,
			Enabled:  true,
			Params:   map[string]any{"hMaxReusableSecs": "30-90", "cMaxReuseTimes": "8-32"},
		},
	)
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatalf("valid custom features rejected: %v", err)
	}
	eff, hdrs := cfg.EffectiveConfig()
	if hdrs["X-Client-Build"] != "chrome-134" {
		t.Fatalf("custom header not applied: %+v", hdrs)
	}
	if eff.XMux.HMaxReusableSecs != "30-90" || eff.XMux.CMaxReuseTimes != "8-32" {
		t.Fatalf("custom xmux not applied: %+v", eff.XMux)
	}

	// Forbidden security weakening feature MUST be rejected
	unsafe := CustomFeature{
		ID:       "bad-insecure",
		Name:     "Disable TLS",
		Category: FeatureCategoryObfs,
		Enabled:  true,
		Params:   map[string]any{"allowInsecure": true},
	}
	if err := ValidateFeature(unsafe); err == nil {
		t.Fatal("expected unsafe feature to be rejected")
	}

	// Fixed heartbeat feature MUST be rejected (Invariant #4)
	heartbeat := CustomFeature{
		ID:       "bad-heartbeat",
		Name:     "Fixed KeepAlive",
		Category: FeatureCategoryXMux,
		Enabled:  true,
		Params:   map[string]any{"hKeepAlivePeriod": 30},
	}
	if err := ValidateFeature(heartbeat); err == nil {
		t.Fatal("expected fixed heartbeat feature to be rejected")
	}
}

func TestWaveDetectorAndAdaptiveGearbox(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Server = "198.51.100.44"
	cfg.ActiveGear = GearVisionReality
	cfg.CDNDomain = "cdn.example.com"
	cfg.BridgeAddress = "198.51.100.99"
	cfg.Seed = 42

	gb, err := NewGearbox(cfg)
	if err != nil {
		t.Fatalf("NewGearbox failed: %v", err)
	}
	if st := gb.Start(true); st != StateConnected {
		t.Fatalf("expected CONNECTED, got %s", st)
	}

	// 1. TSPU 16KB stall wave -> shifts immediately to XHTTP+REALITY
	d1 := gb.Observe(TelemetrySample{NetworkType: "wifi", StalledBytes: 16384})
	if d1.Wave != Wave16KBStall || d1.ToGear != GearXHTTPReality || d1.State != StateShifting {
		t.Fatalf("expected 16KB wave shift to xhttp-reality, got %+v", d1)
	}
	c1 := gb.CommitShift(true, "wifi")
	if !c1.Switched || gb.ActiveGear() != GearXHTTPReality {
		t.Fatalf("expected commit to xhttp-reality, got %+v", c1)
	}

	// 2. SNI TLS reset wave -> rotates SNI donor and shifts to AnyTLS
	prevSNI := gb.CurrentSNIDonor()
	d2 := gb.Observe(TelemetrySample{NetworkType: "wifi", TLSHandshakeReset: true})
	if d2.Wave != WaveSNIReset || d2.ToGear != GearAnyTLSPad || gb.CurrentSNIDonor() == prevSNI {
		t.Fatalf("expected SNI reset shift + SNI rotation, got %+v (prev=%s cur=%s)", d2, prevSNI, gb.CurrentSNIDonor())
	}
	gb.CommitShift(true, "wifi")

	// 3. Mobile ASN whitelist wave -> shifts immediately to RU-Bridge cascade
	d3 := gb.Observe(TelemetrySample{NetworkType: "lte", SYNTimeout: true})
	if d3.Wave != WaveASNWhitelist || d3.ToGear != GearRUBridge {
		t.Fatalf("expected ASN whitelist shift to ru-bridge, got %+v", d3)
	}
	gb.CommitShift(true, "lte")
	if gb.BestGearForNetwork("lte") != GearRUBridge {
		t.Fatalf("expected LTE best gear remembered as ru-bridge, got %s", gb.BestGearForNetwork("lte"))
	}

	// Determinism check: two fresh gearboxes with seed=42 produce identical shift telemetry
	gbA, _ := NewGearbox(cfg)
	gbB, _ := NewGearbox(cfg)
	gbA.Start(true)
	gbB.Start(true)
	rA := gbA.Observe(TelemetrySample{StalledBytes: 16384})
	rB := gbB.Observe(TelemetrySample{StalledBytes: 16384})
	if rA.Dwell != rB.Dwell || !bytes.Equal(rA.ProbeNonce, rB.ProbeNonce) || rA.ToGear != rB.ToGear {
		t.Fatalf("gearbox determinism mismatch: A=%+v B=%+v", rA, rB)
	}
}

func TestInteropExportForHappV2rayNHiddifyAndServerConfigs(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Name = "Poland Aegis"
	cfg.Server = "198.51.100.50"
	cfg.UUID = "11111111-2222-3333-4444-555555555555"
	cfg.PublicKey = "testPublicKey1234567890123456789012345678901"
	cfg.ShortID = "deadbeef"
	cfg.PostQuantumKey = "mlkem768x25519plus.native.0rtt.testkey"
	cfg.CDNDomain = "cdn.example.com"
	cfg.BridgeAddress = "198.51.100.77"

	bundle, err := ExportCompatBundle(cfg)
	if err != nil {
		t.Fatalf("ExportCompatBundle failed: %v", err)
	}
	if !strings.HasPrefix(bundle.ValtisURI, URIScheme) {
		t.Fatalf("missing valtis-aegis:// URI")
	}
	if !strings.HasPrefix(bundle.XHTTPRealityURI, "vless://") || !strings.Contains(bundle.XHTTPRealityURI, "type=xhttp") || !strings.Contains(bundle.XHTTPRealityURI, "xmux") {
		t.Fatalf("invalid Happ/Xray XHTTP URI: %s", bundle.XHTTPRealityURI)
	}
	if !strings.HasPrefix(bundle.VisionRealityURI, "vless://") || !strings.Contains(bundle.VisionRealityURI, "xtls-rprx-vision") {
		t.Fatalf("invalid Vision URI: %s", bundle.VisionRealityURI)
	}
	if !strings.HasPrefix(bundle.AnyTLSURI, "anytls://") {
		t.Fatalf("invalid AnyTLS URI: %s", bundle.AnyTLSURI)
	}
	if !strings.HasPrefix(bundle.CDNURI, "vless://") || !strings.HasPrefix(bundle.BridgeURI, "vless://") {
		t.Fatalf("expected CDN and RU-Bridge URIs exported")
	}
	if !strings.Contains(bundle.XHTTPRealityURI, "aegis=xhttp-reality") ||
		!strings.Contains(bundle.VisionRealityURI, "aegis=vision-reality") ||
		!strings.Contains(bundle.AnyTLSURI, "aegis=anytls-pad") ||
		!strings.Contains(bundle.CDNURI, "aegis=xhttp-cdn") ||
		!strings.Contains(bundle.BridgeURI, "aegis=ru-bridge") {
		t.Fatalf("exported compat URIs missing accurate aegis=<gear> markers: xhttp=%s vis=%s anytls=%s cdn=%s br=%s",
			bundle.XHTTPRealityURI, bundle.VisionRealityURI, bundle.AnyTLSURI, bundle.CDNURI, bundle.BridgeURI)
	}
	if len(bundle.AllCompatURIs) != 5 {
		t.Fatalf("expected 5 standard compat URIs, got %d", len(bundle.AllCompatURIs))
	}

	var xrayDoc, sbDoc map[string]any
	if err := json.Unmarshal([]byte(bundle.XrayServerJSON), &xrayDoc); err != nil {
		t.Fatalf("invalid XrayServerJSON: %v", err)
	}
	if err := json.Unmarshal([]byte(bundle.SingBoxServerJSON), &sbDoc); err != nil {
		t.Fatalf("invalid SingBoxServerJSON: %v", err)
	}

	// Verify sing-box outbound maps for AnyTLS and Vision gears
	anyOb := BuildSingBoxOutboundMap(cfg, GearAnyTLSPad)
	if anyOb["type"] != "anytls" {
		t.Fatalf("expected anytls outbound map, got %+v", anyOb)
	}
	visOb := BuildSingBoxOutboundMap(cfg, GearVisionReality)
	if visOb["type"] != "vless" || visOb["flow"] != "xtls-rprx-vision" {
		t.Fatalf("expected vless vision outbound map, got %+v", visOb)
	}
	if !UsesXraySidecar(cfg, GearXHTTPReality) || !UsesXraySidecar(cfg, GearXHTTPCDN) {
		t.Fatal("expected XHTTP gears to use Xray sidecar")
	}
}

func TestSessionEncryptionZeroMagicBytesAndActiveProbingSplice(t *testing.T) {
	psk := []byte("0123456789abcdef0123456789abcdef")
	srvStatic := testKey(11)
	srvEph := testKey(12)
	hello, wireHello, err := BuildClientHello(rand.New(rand.NewSource(42)), psk, "www.microsoft.com", 1700000000)
	if err != nil {
		t.Fatal(err)
	}
	if pub, ok := VerifyClientHello(wireHello, psk, "www.microsoft.com", 1700000010); !ok || !bytes.Equal(pub, hello.ClientPub) {
		t.Fatal("VerifyClientHello failed within valid window")
	}
	if _, ok := VerifyClientHello(wireHello, psk, "www.microsoft.com", 1700000999); ok {
		t.Fatal("VerifyClientHello must reject expired timestamp")
	}

	cs, err := NewClientSession(hello.ClientPriv, srvStatic.PublicKey().Bytes(), srvEph.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}
	ss, err := NewServerSession(srvStatic, srvEph, hello.ClientPriv.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	if err != nil {
		t.Fatal(err)
	}

	frames := make([][]byte, 0, 250)
	for i := 0; i < 250; i++ {
		msg := bytes.Repeat([]byte("A"), 240)
		w, err := cs.SealFrame(FrameData, uint16(i+1), msg)
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, w)
		ft, sid, plain, err := ss.OpenFrame(w)
		if err != nil || ft != FrameData || sid != uint16(i+1) || !bytes.Equal(plain, msg) {
			t.Fatalf("frame %d open mismatch: ft=%d sid=%d err=%v", i, ft, sid, err)
		}
	}
	if err := VerifyNoStaticOffsets(frames); err != nil {
		t.Fatal(err)
	}
	if cs.Shaper().OverheadRatio() > MaxPaddingBudget {
		t.Fatalf("padding overhead exceeded budget: %.2f%%", cs.Shaper().OverheadRatio()*100)
	}

	// Active probing splice test: unauthorized scanner receives genuine SNI donor HTTP banner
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
				buf := make([]byte, 256)
				_, _ = conn.Read(buf)
				_, _ = conn.Write([]byte("HTTP/1.1 301 Moved Permanently\r\nServer: Microsoft-IIS/10.0\r\n\r\n"))
			}(c)
		}
	}()

	srvLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srvLn.Close()
	go func() {
		for {
			c, err := srvLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = HandleProbingConnection(conn, psk, "www.microsoft.com", donorLn.Addr().String(), time.Now().UTC().Unix(), func(c net.Conn, _ []byte) error {
					_, _ = c.Write([]byte("AEGIS-AUTH-OK"))
					return nil
				})
			}(c)
		}
	}()

	probeConn, err := net.DialTimeout("tcp", srvLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = probeConn.Write([]byte("GET / HTTP/1.1\r\nHost: www.microsoft.com\r\n\r\n"))
	body, _ := io.ReadAll(probeConn)
	_ = probeConn.Close()
	if !strings.Contains(string(body), "Microsoft-IIS/10.0") || strings.Contains(string(body), "AEGIS-AUTH-OK") {
		t.Fatalf("active prober did not receive donor camouflage response: %q", string(body))
	}

	// Authorized client passes HandleProbingConnection -> invokes onAuth
	authConn, err := net.DialTimeout("tcp", srvLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, liveWire, err := BuildClientHello(rand.New(rand.NewSource(77)), psk, "www.microsoft.com", time.Now().UTC().Unix())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = authConn.Write(liveWire)
	authBody, _ := io.ReadAll(authConn)
	_ = authConn.Close()
	if !strings.Contains(string(authBody), "AEGIS-AUTH-OK") {
		t.Fatalf("authorized client expected AEGIS-AUTH-OK, got %q", string(authBody))
	}
}

func TestOutboundDialContextBuildXrayURIAndAllFeatureCategories(t *testing.T) {
	// 1. Local TLS 1.3 server for DialContext primary path + raw TCP server for fallback path
	privKey, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(crand.Reader, tmpl, tmpl, &privKey.PublicKey, privKey)
	if err != nil {
		t.Fatal(err)
	}
	tlsLn, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: privKey}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tlsLn.Close()
	go func() {
		for {
			c, err := tlsLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.(*tls.Conn).Handshake()
			}(c)
		}
	}()

	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer rawLn.Close()
	go func() {
		for {
			c, err := rawLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 256)
				_, _ = conn.Read(buf)
			}(c)
		}
	}()

	cfg := DefaultConfig()
	cfg.Server = "127.0.0.1"
	cfg.ServerPort = tlsLn.Addr().(*net.TCPAddr).Port
	cfg.CDNDomain = "cdn.example.com"
	cfg.CDNAddress = "127.0.0.1"
	cfg.CDNPort = tlsLn.Addr().(*net.TCPAddr).Port
	cfg.BridgeAddress = "127.0.0.1"
	cfg.BridgePort = rawLn.Addr().(*net.TCPAddr).Port
	cfg.BridgeSNI = "ya.ru"
	cfg.CustomFeatures = append(cfg.CustomFeatures,
		CustomFeature{ID: "f-pad", Name: "Pad", Category: FeatureCategoryPadding, Enabled: true, Params: map[string]any{"paddingBudget": 0.11, "paddingScheme": []string{"stop=4", "0=50-100"}}},
		CustomFeature{ID: "f-frag", Name: "Frag", Category: FeatureCategoryFragment, Enabled: true, Params: map[string]any{"mode": "disorder", "lengthRange": "30-70", "intervalRange": "5-15"}},
		CustomFeature{ID: "f-sni", Name: "SNI", Category: FeatureCategorySNI, Enabled: true, Params: map[string]any{"sni": "www.apple.com", "fingerprint": "firefox", "pool": "www.apple.com,www.microsoft.com"}},
		CustomFeature{ID: "f-tr", Name: "Tr", Category: FeatureCategoryTransport, Enabled: true, Params: map[string]any{"xhttpMode": "packet-up", "xhttpPath": "/cdn/v3", "xhttpHost": "api.example.com"}},
		CustomFeature{ID: "f-sp", Name: "Split", Category: FeatureCategorySplit, Enabled: true, Params: map[string]any{"address": "198.51.100.80", "path": "/dl", "host": "dl.example.com", "sni": "dl.example.com"}},
		CustomFeature{ID: "f-off", Name: "Off", Category: FeatureCategoryHeader, Enabled: false, Params: map[string]any{"X-Off": "1"}},
	)
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}
	eff, _ := cfg.EffectiveConfig()
	if eff.XHTTPMode != "packet-up" || eff.XHTTPPath != "/cdn/v3" || !eff.DownloadSplit.Enabled || eff.Fingerprint != "firefox" {
		t.Fatalf("feature pipeline did not apply all categories: %+v", eff)
	}

	ob, err := NewOutbound(context.Background(), nil, nil, "proxy", cfg)
	if err != nil {
		t.Fatal(err)
	}
	aob := ob.(*Outbound)
	if aob.Type() != TypeName || aob.Tag() != "proxy" || len(aob.Network()) != 2 || aob.Dependencies() != nil || aob.Config().Server != "127.0.0.1" || aob.Gearbox() == nil {
		t.Fatalf("unexpected outbound metadata")
	}
	// Self-signed TLS server MUST be rejected (no InsecureSkipVerify MITM!) and raw TCP MUST fail closed (no plaintext downgrade!)
	if _, err := aob.DialContext(context.Background(), "tcp", M.ParseSocksaddr("example.com:443")); err == nil {
		t.Fatal("DialContext MUST fail closed on untrusted self-signed cert (zero InsecureSkipVerify)")
	}
	if _, err := aob.ListenPacket(context.Background(), M.ParseSocksaddr("example.com:443")); err == nil {
		t.Fatal("expected ListenPacket to return TCP/H2 routed notice error")
	}

	rawCfg := DefaultConfig()
	rawCfg.Server = "127.0.0.1"
	rawCfg.ServerPort = rawLn.Addr().(*net.TCPAddr).Port
	rawOb, err := NewOutbound(context.Background(), nil, nil, "raw-proxy", rawCfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawOb.DialContext(context.Background(), "tcp", M.ParseSocksaddr("example.com:443")); err == nil {
		t.Fatal("DialContext MUST fail closed on raw non-TLS peer (zero plaintext TCP downgrade)")
	}

	// BuildXrayClientURI for both XHTTP Reality and XHTTP CDN
	u1, err := BuildXrayClientURI(cfg, GearXHTTPReality)
	if err != nil || !strings.Contains(u1, "security=reality") || !strings.Contains(u1, "downloadSettings") {
		t.Fatalf("unexpected BuildXrayClientURI(reality): %q err=%v", u1, err)
	}
	u2, err := BuildXrayClientURI(cfg, GearXHTTPCDN)
	if err != nil || !strings.Contains(u2, "security=tls") {
		t.Fatalf("unexpected BuildXrayClientURI(cdn): %q err=%v", u2, err)
	}
	brOb := BuildSingBoxOutboundMap(cfg, GearRUBridge)
	if brOb["type"] != "vless" || brOb["server"] != "127.0.0.1" {
		t.Fatalf("unexpected RU-Bridge outbound map: %+v", brOb)
	}
	if sid := GenerateRandomShortID(); len(sid) != 16 {
		t.Fatalf("expected 16-char hex shortID, got %q", sid)
	}
}

func TestStateMachineGearboxPinnedFallbackAndShaperSampling(t *testing.T) {
	// Exercise complete FSM states + outcomes (Invariant #3)
	sm := NewStateMachine()
	for _, tc := range []struct {
		out  Outcome
		want State
	}{
		{OutcomeTimeout, StateIdle},
		{OutcomeStart, StateProbing},
		{OutcomeTimeout, StateShifting},
		{OutcomeError, StateDegraded},
		{OutcomeSuccess, StateConnected},
		{OutcomeSuccess, StateConnected},
		{OutcomeError, StateDegraded},
		{OutcomeTimeout, StateShifting},
		{OutcomeSuccess, StateConnected},
		{OutcomeClose, StateClosed},
		{OutcomeStart, StateProbing},
		{OutcomeReset, StateIdle},
	} {
		got, err := sm.Step(tc.out, "test")
		if err != nil || got != tc.want {
			t.Fatalf("FSM step %s: got %s err=%v want %s", tc.out, got, err, tc.want)
		}
	}
	if sm.Current() != StateIdle || len(sm.History()) < 10 {
		t.Fatalf("unexpected FSM final state/history: %s (%d)", sm.Current(), len(sm.History()))
	}

	// Gearbox pinned mode + non-immediate degradation + failed CommitShift ladder advance + all waves
	cfg := DefaultConfig()
	cfg.Server = "198.51.100.20"
	cfg.Mode = "pinned"
	gbPinned, err := NewGearbox(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gbPinned.Start(false)
	dPinned := gbPinned.Observe(TelemetrySample{StalledBytes: 16384})
	if dPinned.ToGear != cfg.ActiveGear || dPinned.Switched {
		t.Fatalf("pinned gearbox must not shift gear: %+v", dPinned)
	}

	cfg.Mode = "auto"
	gb, err := NewGearbox(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gb.Start(true)
	// Healthy telemetry
	if d := gb.Observe(TelemetrySample{NetworkType: "wifi", RTTMs: 35}); d.Wave != WaveNone {
		t.Fatalf("expected WaveNone, got %+v", d)
	}
	// ML throttle (1st degraded -> DEGRADED, 2nd -> SHIFTING)
	dML1 := gb.Observe(TelemetrySample{LongFlowThrottled: true})
	if dML1.Wave != WaveMLFlowThrottle || dML1.State != StateDegraded {
		t.Fatalf("expected DEGRADED on first ML throttle, got %+v", dML1)
	}
	dML2 := gb.Observe(TelemetrySample{LongFlowThrottled: true})
	if dML2.State != StateShifting {
		t.Fatalf("expected SHIFTING on second ML throttle, got %+v", dML2)
	}
	// Failed CommitShift advances along ladder cleanly
	dFail := gb.CommitShift(false, "wifi")
	if dFail.Switched || dFail.ToGear == "" {
		t.Fatalf("expected fallback gear on failed CommitShift, got %+v", dFail)
	}
	gb.CommitShift(true, "wifi")
	if gb.ShiftCount() < 1 || gb.LastWave() != WaveMLFlowThrottle {
		t.Fatalf("unexpected gearbox counters: shifts=%d wave=%s", gb.ShiftCount(), gb.LastWave())
	}
	// UDP block wave classification
	if ClassifyWave(TelemetrySample{UDPSilentDrop: true}) != WaveUDPBlock {
		t.Fatal("expected WaveUDPBlock")
	}

	// Shaper HTTPS-aligned sampling + battery mode zero padding
	sh := NewTrafficShaper(42, 0.12, 1380, false)
	for i := 0; i < 60; i++ {
		sz, iat := sh.SampleHTTPSAlignedPacket()
		if sz < 64 || sz > 1320 || iat < 0.1 || iat > 14.0 {
			t.Fatalf("out-of-range shaped packet: sz=%d iat=%.2f", sz, iat)
		}
		_ = sh.NextPadding(sz)
	}
	batSh := NewTrafficShaper(42, 0.12, 1380, true)
	if pad := batSh.NextPadding(200); pad != 0 {
		t.Fatalf("battery mode must add 0 padding, got %d", pad)
	}

	// Feature validation negative branches (allowlist + CRLF + forbidden headers + replay + two-time-pad check)
	for _, bad := range []CustomFeature{
		{ID: "", Name: "Empty", Category: FeatureCategoryHeader},
		{ID: "ok-id", Name: "", Category: FeatureCategoryHeader},
		{ID: "ok-id", Name: "BadCat", Category: FeatureCategory("bogus")},
		{ID: "bad-hdr", Name: "Host Override", Category: FeatureCategoryHeader, Params: map[string]any{"Host": "evil.com"}},
		{ID: "bad-crlf", Name: "CRLF", Category: FeatureCategoryHeader, Params: map[string]any{"X-Test": "a\r\nX-Inject: 1"}},
		{ID: "bad-split", Name: "PlainSplit", Category: FeatureCategorySplit, Params: map[string]any{"security": "none"}},
	} {
		if err := ValidateFeature(bad); err == nil {
			t.Fatalf("expected ValidateFeature error for %+v", bad)
		}
	}

	// Replay cache MUST reject duplicate ClientHello & tail tampering MUST fail HMAC verification
	psk := []byte("0123456789abcdef0123456789abcdef")
	rc := NewReplayCache()
	_, wHello, err := BuildClientHello(nil, psk, "www.microsoft.com", 1700000000)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := VerifyClientHelloWithReplay(wHello, psk, "www.microsoft.com", 1700000005, rc); !ok {
		t.Fatal("first ClientHello must succeed")
	}
	if _, ok := VerifyClientHelloWithReplay(wHello, psk, "www.microsoft.com", 1700000006, rc); ok {
		t.Fatal("replayed ClientHello MUST be rejected")
	}
	tampered := append([]byte(nil), wHello...)
	tampered[100] ^= 0xFF // flip camouflage tail byte
	if _, ok := VerifyClientHello(tampered, psk, "www.microsoft.com", 1700000005); ok {
		t.Fatal("tampered camouflage tail MUST fail authentication")
	}

	// Directional header keys MUST differ (no two-time pad) + AAD length tamper MUST fail
	cPriv, sStat, sEph := testKey(1), testKey(2), testKey(3)
	cs, _ := NewClientSession(cPriv, sStat.PublicKey().Bytes(), sEph.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	ss, _ := NewServerSession(sStat, sEph, cPriv.PublicKey().Bytes(), psk, 42, 0.12, 1380, false)
	if bytes.Equal(cs.sendHdrKey[:], ss.sendHdrKey[:]) {
		t.Fatal("two-time pad violation: C2S and S2C header keys must be distinct")
	}
	if _, _, _, err := ss.OpenFrame(make([]byte, 40)); err == nil {
		t.Fatal("expected bogus frame open error")
	}

	// REALITY keygen + HKDF DecodePSK incorporates PublicKey
	privK, pubK, sid, err := GenerateREALITYKeyPair()
	if err != nil || len(privK) < 40 || len(pubK) < 40 || len(sid) != 16 {
		t.Fatalf("GenerateREALITYKeyPair failed: err=%v", err)
	}
	cfgA := DefaultConfig()
	cfgA.Server = "198.51.100.1"
	cfgA.UUID = "11111111-2222-3333-4444-555555555555"
	cfgA.PublicKey = pubK
	cfgB := cfgA
	cfgB.PublicKey = privK
	pA, _ := cfgA.DecodePSK()
	pB, _ := cfgB.DecodePSK()
	if bytes.Equal(pA, pB) {
		t.Fatal("DecodePSK MUST depend on PublicKey (HKDF, no 32-byte UUID truncation)")
	}

	// EffectiveDialHost, EffectiveBridgeSNI, EffectiveAnyTLSSNI, RandomAnyTLSPaddingScheme, BridgeOnly EU IP hiding
	if CryptoRandSeed() <= 0 {
		t.Fatal("CryptoRandSeed must return positive non-zero int64")
	}
	ps := RandomAnyTLSPaddingScheme()
	if len(ps) < 5 || !strings.HasPrefix(ps[0], "stop=") {
		t.Fatalf("unexpected RandomAnyTLSPaddingScheme: %v", ps)
	}
	brCfg := DefaultConfig()
	brCfg.Server = "198.51.100.77"
	brCfg.PublicKey = pubK
	brCfg.ShortID = sid
	brCfg.BridgeAddress = "203.0.113.88"
	brCfg.BridgePort = 443
	brCfg.BridgeSNI = "vk.com"
	brCfg.BridgeOnly = true
	brCfg.CDNDomain = "cdn.example.net"
	brCfg.AnyTLSSNI = "anytls.example.net"
	if h, p := brCfg.EffectiveDialHost(GearRUBridge); h != "203.0.113.88" || p != 443 {
		t.Fatalf("EffectiveDialHost(GearRUBridge) = %s:%d", h, p)
	}
	if h, p := brCfg.EffectiveDialHost(GearXHTTPCDN); h != "cdn.example.net" || p != 443 {
		t.Fatalf("EffectiveDialHost(GearXHTTPCDN) = %s:%d", h, p)
	}
	if brCfg.EffectiveBridgeSNI() != "vk.com" || brCfg.EffectiveAnyTLSSNI() != "anytls.example.net" {
		t.Fatalf("unexpected bridge/anytls SNI: %s / %s", brCfg.EffectiveBridgeSNI(), brCfg.EffectiveAnyTLSSNI())
	}
	bundle, err := ExportCompatBundle(brCfg)
	if err != nil {
		t.Fatalf("ExportCompatBundle(BridgeOnly) failed: %v", err)
	}
	for _, u := range bundle.AllCompatURIs {
		if strings.Contains(u, "198.51.100.77") {
			t.Fatalf("BridgeOnly MUST NOT leak EU exit IP 198.51.100.77 in exported compat URI: %s", u)
		}
	}
	if !strings.Contains(bundle.BridgeURI, "203.0.113.88") || !strings.Contains(bundle.BridgeURI, "sni=vk.com") {
		t.Fatalf("expected RU bridge URI with vk.com SNI, got %s", bundle.BridgeURI)
	}
}
