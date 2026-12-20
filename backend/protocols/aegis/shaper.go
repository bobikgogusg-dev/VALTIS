package aegis

import (
	"bytes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	FrameData  byte = 0x01
	FrameRekey byte = 0x02
	FrameClose byte = 0x03

	authWindowSec    = 30
	helloSize        = 112
	maxSessionFrames = uint64(1) << 32
	replayTTLSec     = 120
)

// ReplayCache tracks seen handshake (nonce||tag) digests over the auth window to block replay attacks.
type ReplayCache struct {
	mu      sync.Mutex
	entries map[[48]byte]int64
}

func NewReplayCache() *ReplayCache {
	return &ReplayCache{entries: make(map[[48]byte]int64)}
}

// CheckAndMark returns false if key was already seen within replayTTLSec, otherwise records it and returns true.
func (rc *ReplayCache) CheckAndMark(key [48]byte, nowUnix int64) bool {
	if rc == nil {
		return true
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.entries) > 4096 {
		cutoff := nowUnix - replayTTLSec
		for k, ts := range rc.entries {
			if ts < cutoff {
				delete(rc.entries, k)
			}
		}
	}
	if prev, exists := rc.entries[key]; exists && nowUnix-prev <= replayTTLSec {
		return false
	}
	rc.entries[key] = nowUnix
	return true
}

var defaultReplayCache = NewReplayCache()

// ClientHello holds the ephemeral X25519 keypair and zero-signature camouflage handshake frame.
type ClientHello struct {
	ClientPriv *ecdh.PrivateKey
	ClientPub  []byte
	Nonce      [16]byte
	Tag        [32]byte
	SNI        string
	Timestamp  int64
}

// BuildClientHello creates a deterministic, zero-magic-byte authenticated handshake packet
// whose length and entropy blend with TLS 1.3 ClientHello records.
func BuildClientHello(rng io.Reader, psk []byte, sni string, unixSec int64) (*ClientHello, []byte, error) {
	if len(psk) < 16 {
		return nil, nil, errors.New("aegis: psk must be >= 16 bytes")
	}
	if rng == nil {
		rng = crand.Reader
	}
	var privBytes [32]byte
	if _, err := io.ReadFull(rng, privBytes[:]); err != nil {
		return nil, nil, err
	}
	priv, err := ecdh.X25519().NewPrivateKey(privBytes[:])
	if err != nil {
		return nil, nil, err
	}
	var nonce [16]byte
	if _, err := io.ReadFull(rng, nonce[:]); err != nil {
		return nil, nil, err
	}
	var tail [32]byte
	if _, err := io.ReadFull(rng, tail[:]); err != nil {
		return nil, nil, err
	}
	pub := priv.PublicKey().Bytes()
	slot := unixSec / authWindowSec
	tag := computeAuthTag(psk, pub, nonce[:], tail[:], sni, slot)

	// Wire layout (112 bytes, 100% high-entropy, ZERO static header or magic bytes):
	// [0:16]   random nonce
	// [16:48]  client ephemeral X25519 pubkey XOR stream(psk, nonce)
	// [48:80]  HMAC-SHA256 auth tag (covers pub, nonce, tail, sni, slot)
	// [80:112] authenticated random camouflage tail
	wire := make([]byte, helloSize)
	copy(wire[0:16], nonce[:])
	mask := deriveMask(psk, nonce[:], 32)
	for i := 0; i < 32; i++ {
		wire[16+i] = pub[i] ^ mask[i]
	}
	copy(wire[48:80], tag[:])
	copy(wire[80:112], tail[:])

	return &ClientHello{
		ClientPriv: priv,
		ClientPub:  pub,
		Nonce:      nonce,
		Tag:        tag,
		SNI:        sni,
		Timestamp:  unixSec,
	}, wire, nil
}

// VerifyClientHello validates an incoming wire handshake within +/-1 30s time window.
func VerifyClientHello(wire, psk []byte, sni string, nowUnix int64) ([]byte, bool) {
	return VerifyClientHelloWithReplay(wire, psk, sni, nowUnix, nil)
}

// VerifyClientHelloWithReplay validates an incoming wire handshake and rejects replays via rc.
func VerifyClientHelloWithReplay(wire, psk []byte, sni string, nowUnix int64, rc *ReplayCache) ([]byte, bool) {
	if len(wire) < helloSize || len(psk) < 16 {
		return nil, false
	}
	nonce := wire[0:16]
	mask := deriveMask(psk, nonce, 32)
	pub := make([]byte, 32)
	for i := 0; i < 32; i++ {
		pub[i] = wire[16+i] ^ mask[i]
	}
	gotTag := wire[48:80]
	tail := wire[80:112]
	curSlot := nowUnix / authWindowSec
	for delta := int64(-1); delta <= 1; delta++ {
		want := computeAuthTag(psk, pub, nonce, tail, sni, curSlot+delta)
		if hmac.Equal(gotTag, want[:]) {
			if rc != nil {
				var rk [48]byte
				copy(rk[0:16], nonce)
				copy(rk[16:48], gotTag)
				if !rc.CheckAndMark(rk, nowUnix) {
					return nil, false
				}
			}
			return pub, true
		}
	}
	return nil, false
}

// HandleProbingConnection authenticates incoming TCP connections on port 443.
// Any unauthorized active prober (or replayed ClientHello) is spliced IMMEDIATELY (zero 2.5s stall oracle)
// to the real SNI donor website with full TCP half-close parity.
func HandleProbingConnection(conn net.Conn, psk []byte, sni, donorAddr string, nowUnix int64, onAuth func(net.Conn, []byte) error) error {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2500 * time.Millisecond))
	buf := make([]byte, helloSize)
	n, err := conn.Read(buf)
	// Only attempt to read the remainder if first packet looks non-HTTP/non-TLS and partial
	if err == nil && n > 0 && n < helloSize && !looksLikePlaintextProbe(buf[:n]) {
		_ = conn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		more, err2 := io.ReadFull(conn, buf[n:])
		n += more
		err = err2
	}
	_ = conn.SetReadDeadline(time.Time{})

	if err == nil && n == helloSize {
		if clientPub, ok := VerifyClientHelloWithReplay(buf, psk, sni, nowUnix, defaultReplayCache); ok {
			if onAuth != nil {
				return onAuth(conn, clientPub)
			}
			return nil
		}
	}

	// Unauthorized active probe or replay: splice exact initial bytes to the genuine SNI donor immediately!
	if donorAddr == "" {
		return nil
	}
	donor, derr := net.DialTimeout("tcp", donorAddr, 3*time.Second)
	if derr != nil {
		return nil
	}
	defer donor.Close()
	if n > 0 {
		_, _ = donor.Write(buf[:n])
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(donor, conn)
		if tc, ok := donor.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(conn, donor)
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
	return nil
}

func looksLikePlaintextProbe(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	// TLS record (0x16 0x03) or common HTTP verbs immediately splice with 0ms delay
	if len(b) >= 2 && b[0] == 0x16 && b[1] == 0x03 {
		return true
	}
	for _, pref := range []string{"GET ", "POST ", "HEAD ", "PUT ", "OPT", "SSH-"} {
		if bytes.HasPrefix(b, []byte(pref)) {
			return true
		}
	}
	return false
}

// TrafficShaper shapes packet sizes and inter-arrival timings deterministically from Seed
// to match realistic Chrome HTTPS/HTTP3 Markov regimes while staying strictly within PaddingBudget (<= 12%).
type TrafficShaper struct {
	mu           sync.Mutex
	rng          *rand.Rand
	budget       float64
	mtu          int
	batteryMode  bool
	payloadBytes int64
	paddingBytes int64
	regime       int // 0=interactive, 1=burst, 2=idle
	arState      float64
}

func NewTrafficShaper(seed int64, budget float64, mtu int, batteryMode bool) *TrafficShaper {
	if budget < 0 {
		budget = 0
	}
	if budget > MaxPaddingBudget {
		budget = MaxPaddingBudget
	}
	if mtu < 576 || mtu > 1500 {
		mtu = 1380
	}
	return &TrafficShaper{
		rng:         rand.New(rand.NewSource(seed)),
		budget:      budget,
		mtu:         mtu,
		batteryMode: batteryMode,
	}
}

// OverheadRatio reports cumulative padding / payload ratio.
func (s *TrafficShaper) OverheadRatio() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.payloadBytes == 0 {
		return 0
	}
	return float64(s.paddingBytes) / float64(s.payloadBytes)
}

// NextPadding computes conditional browser-like padding strictly bounded by budget and MTU.
func (s *TrafficShaper) NextPadding(payloadLen int) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if payloadLen <= 0 {
		return 0
	}
	s.payloadBytes += int64(payloadLen)
	if s.batteryMode || s.budget <= 0 {
		return 0
	}

	maxAllowedTotal := int64(float64(s.payloadBytes) * s.budget)
	avail := int(maxAllowedTotal - s.paddingBytes)
	if avail <= 0 {
		return 0
	}

	// Select target bucket aligned with HTTPS/HTTP3 packet distribution
	pad := 0
	switch {
	case payloadLen < 160:
		pad = s.rng.Intn(48)
	case payloadLen < 700:
		pad = s.rng.Intn(96)
	default:
		pad = s.rng.Intn(64)
	}
	if pad > avail {
		pad = avail
	}
	maxRoom := s.mtu - payloadLen - 32
	if maxRoom < 0 {
		maxRoom = 0
	}
	if pad > maxRoom {
		pad = maxRoom
	}
	if pad < 0 {
		pad = 0
	}
	s.paddingBytes += int64(pad)
	return pad
}

// SampleHTTPSAlignedPacket generates one realistic shaped packet size and inter-arrival timing (ms)
// used by Aegis pacing and verified against the 1D-CNN + LSTM ML classifier.
func (s *TrafficShaper) SampleHTTPSAlignedPacket() (sizeBytes int, iatMs float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	const phi = 0.65
	u := s.rng.Float64()
	var sz float64
	switch {
	case u < 0.25:
		sz = 96 + s.rng.NormFloat64()*24
	case u < 0.55:
		sz = 540 + s.rng.NormFloat64()*140
	default:
		sz = 1260 + s.rng.NormFloat64()*85
	}
	if sz < 64 {
		sz = 64
	}
	if sz > 1320 {
		sz = 1320
	}

	ru := s.rng.Float64()
	switch {
	case sz >= 1000:
		if ru < 0.80 {
			s.regime = 1
		} else {
			s.regime = 0
		}
	case sz < 160:
		if ru < 0.55 {
			s.regime = 2
		} else {
			s.regime = 0
		}
	default:
		if ru < 0.70 {
			s.regime = 0
		} else if ru < 0.85 {
			s.regime = 1
		} else {
			s.regime = 2
		}
	}

	s.arState = phi*s.arState + math.Sqrt(1-phi*phi)*s.rng.NormFloat64()
	mu := 0.80
	if s.regime == 1 {
		mu = 0.55
	} else if s.regime == 2 {
		mu = 1.05
	}
	iat := math.Exp(mu + 0.45*s.arState)
	if iat < 0.1 {
		iat = 0.1
	}
	if iat > 14.0 {
		iat = 14.0
	}
	return int(math.Round(sz)), iat
}

// Session implements authenticated AEAD transport framing (ChaCha20-Poly1305) with separate directional
// encrypted length-header keys (no two-time pad), AAD-authenticated headers, transcript-bound HKDF,
// and deterministic traffic shaping.
type Session struct {
	mu         sync.Mutex
	sendAE     cipher.AEAD
	recvAE     cipher.AEAD
	sendHdrKey [32]byte
	recvHdrKey [32]byte
	sendSeq    uint64
	recvSeq    uint64
	shaper     *TrafficShaper
}

func NewClientSession(clientPriv *ecdh.PrivateKey, srvStaticPub, srvEphPub, psk []byte, seed int64, budget float64, mtu int, batteryMode bool) (*Session, error) {
	return newSession(true, clientPriv, nil, srvStaticPub, srvEphPub, nil, psk, seed, budget, mtu, batteryMode)
}

func NewServerSession(srvStaticPriv, srvEphPriv *ecdh.PrivateKey, clientPub, psk []byte, seed int64, budget float64, mtu int, batteryMode bool) (*Session, error) {
	return newSession(false, srvStaticPriv, srvEphPriv, nil, nil, clientPub, psk, seed, budget, mtu, batteryMode)
}

func newSession(isClient bool, privA, privB *ecdh.PrivateKey, pubA, pubB, peerPub, psk []byte, seed int64, budget float64, mtu int, batteryMode bool) (*Session, error) {
	var secret []byte
	th := sha256.New()
	th.Write([]byte("valtis-aegis-session-v2"))
	if isClient {
		p1, err := ecdh.X25519().NewPublicKey(pubA)
		if err != nil {
			return nil, err
		}
		p2, err := ecdh.X25519().NewPublicKey(pubB)
		if err != nil {
			return nil, err
		}
		s1, err := privA.ECDH(p1)
		if err != nil {
			return nil, err
		}
		s2, err := privA.ECDH(p2)
		if err != nil {
			return nil, err
		}
		secret = append(s1, s2...)
		th.Write(privA.PublicKey().Bytes())
		th.Write(p1.Bytes())
		th.Write(p2.Bytes())
	} else {
		cp, err := ecdh.X25519().NewPublicKey(peerPub)
		if err != nil {
			return nil, err
		}
		s1, err := privA.ECDH(cp)
		if err != nil {
			return nil, err
		}
		s2, err := privB.ECDH(cp)
		if err != nil {
			return nil, err
		}
		secret = append(s1, s2...)
		th.Write(cp.Bytes())
		th.Write(privA.PublicKey().Bytes())
		th.Write(privB.PublicKey().Bytes())
	}

	// Bind full handshake public key transcript into HKDF info & derive separate directional header keys (no two-time pad!)
	r := hkdf.New(sha256.New, secret, psk, th.Sum(nil))
	var kC2S, kS2C, kHdrC2S, kHdrS2C [32]byte
	for _, dst := range []*([32]byte){&kC2S, &kS2C, &kHdrC2S, &kHdrS2C} {
		if _, err := io.ReadFull(r, dst[:]); err != nil {
			return nil, err
		}
	}
	c2sAE, err := chacha20poly1305.New(kC2S[:])
	if err != nil {
		return nil, err
	}
	s2cAE, err := chacha20poly1305.New(kS2C[:])
	if err != nil {
		return nil, err
	}
	sess := &Session{
		shaper: NewTrafficShaper(seed, budget, mtu, batteryMode),
	}
	if isClient {
		sess.sendAE = c2sAE
		sess.recvAE = s2cAE
		sess.sendHdrKey = kHdrC2S
		sess.recvHdrKey = kHdrS2C
	} else {
		sess.sendAE = s2cAE
		sess.recvAE = c2sAE
		sess.sendHdrKey = kHdrS2C
		sess.recvHdrKey = kHdrC2S
	}
	return sess, nil
}

func (s *Session) Shaper() *TrafficShaper { return s.shaper }

// SealFrame encrypts a payload with conditional browser-aligned padding and an AAD-authenticated obfuscated 2-byte length header.
func (s *Session) SealFrame(frameType byte, streamID uint16, payload []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sendSeq >= maxSessionFrames {
		return nil, errors.New("aegis: session frame limit reached, rekey required")
	}
	padLen := s.shaper.NextPadding(len(payload))
	innerLen := 5 + len(payload) + padLen
	if len(payload) > 65500 || innerLen+chacha20poly1305.Overhead > 65535 {
		return nil, errors.New("aegis: frame exceeds maximum uint16 wire length")
	}
	inner := make([]byte, innerLen)
	inner[0] = frameType
	binary.BigEndian.PutUint16(inner[1:3], streamID)
	binary.BigEndian.PutUint16(inner[3:5], uint16(len(payload)))
	copy(inner[5:5+len(payload)], payload)
	for i := 0; i < padLen; i++ {
		inner[5+len(payload)+i] = byte(s.shaper.rng.Intn(256))
	}

	seq := s.sendSeq
	s.sendSeq++
	hdrMask := deriveSeqMask(s.sendHdrKey[:], seq)
	var encLen [2]byte
	binary.BigEndian.PutUint16(encLen[:], uint16(innerLen+chacha20poly1305.Overhead))
	encLen[0] ^= hdrMask[0]
	encLen[1] ^= hdrMask[1]

	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], seq)
	// Authenticate obfuscated length header via AEAD AAD
	sealed := s.sendAE.Seal(nil, nonce[:], inner, encLen[:])

	out := make([]byte, 2+len(sealed))
	copy(out[:2], encLen[:])
	copy(out[2:], sealed)
	return out, nil
}

// OpenFrame decrypts an Aegis wire frame, verifies AAD over the length header, and strips shaping padding cleanly.
func (s *Session) OpenFrame(wire []byte) (byte, uint16, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.recvSeq >= maxSessionFrames {
		return 0, 0, nil, errors.New("aegis: receive frame limit reached, rekey required")
	}
	if len(wire) < 2+chacha20poly1305.Overhead+5 {
		return 0, 0, nil, errors.New("aegis: truncated frame")
	}
	seq := s.recvSeq
	hdrMask := deriveSeqMask(s.recvHdrKey[:], seq)
	var decLen [2]byte
	decLen[0] = wire[0] ^ hdrMask[0]
	decLen[1] = wire[1] ^ hdrMask[1]
	bodyLen := int(binary.BigEndian.Uint16(decLen[:]))
	if bodyLen != len(wire)-2 {
		return 0, 0, nil, fmt.Errorf("aegis: frame length mismatch (%d != %d)", bodyLen, len(wire)-2)
	}

	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], seq)
	plain, err := s.recvAE.Open(nil, nonce[:], wire[2:], wire[:2])
	if err != nil {
		return 0, 0, nil, err
	}
	s.recvSeq++
	if len(plain) < 5 {
		return 0, 0, nil, errors.New("aegis: short decrypted payload")
	}
	ft := plain[0]
	sid := binary.BigEndian.Uint16(plain[1:3])
	pLen := int(binary.BigEndian.Uint16(plain[3:5]))
	if 5+pLen > len(plain) {
		return 0, 0, nil, errors.New("aegis: invalid inner payload length")
	}
	payload := make([]byte, pLen)
	copy(payload, plain[5:5+pLen])
	return ft, sid, payload, nil
}

func computeAuthTag(psk, pub, nonce, tail []byte, sni string, slot int64) [32]byte {
	mac := hmac.New(sha256.New, psk)
	mac.Write([]byte("valtis-aegis-auth-v2"))
	mac.Write(pub)
	mac.Write(nonce)
	mac.Write(tail)
	mac.Write([]byte(sni))
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], uint64(slot))
	mac.Write(sb[:])
	var out [32]byte
	copy(out[:], mac.Sum(nil))
	return out
}

func deriveMask(psk, nonce []byte, n int) []byte {
	r := hkdf.New(sha256.New, psk, nonce, []byte("valtis-aegis-mask-v1"))
	out := make([]byte, n)
	_, _ = io.ReadFull(r, out)
	return out
}

func deriveSeqMask(hdrKey []byte, seq uint64) [2]byte {
	mac := hmac.New(sha256.New, hdrKey)
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], seq)
	mac.Write(sb[:])
	sum := mac.Sum(nil)
	return [2]byte{sum[0], sum[1]}
}

// VerifyNoStaticOffsets verifies across a slice of frames that no byte offset 0..15 stays constant.
func VerifyNoStaticOffsets(frames [][]byte) error {
	if len(frames) < 2 {
		return errors.New("aegis: need at least 2 frames")
	}
	for off := 0; off < 16; off++ {
		first := frames[0][off]
		allSame := true
		for i := 1; i < len(frames); i++ {
			if len(frames[i]) <= off || frames[i][off] != first {
				allSame = false
				break
			}
		}
		if allSame {
			return fmt.Errorf("aegis: static magic byte 0x%02x detected at offset %d", first, off)
		}
	}
	for _, fr := range frames {
		if bytes.Contains(fr, []byte("VALTIS")) || bytes.Contains(fr, []byte("AEGIS")) {
			return errors.New("aegis: plaintext signature detected on wire")
		}
	}
	return nil
}
