package ghost

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"sync"

	"golang.org/x/crypto/chacha20"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	FrameData       byte = 0x01
	FrameRotate     byte = 0x02
	FrameRotateAck  byte = 0x03
	FrameProbe      byte = 0x04
	FrameChainInner byte = 0x05

	wireHeaderLen = 8
	wireNonceLen  = 12
)

// PolyFormat holds a per-epoch HKDF-derived polymorphic wire layout (zero fixed magic bytes).
type PolyFormat struct {
	EpochID    uint32
	EpochSalt  [32]byte
	FieldOrder [5]int // Permutation of [frameType, streamID, payloadLen, padLen, flags]
}

// DerivePolyFormat derives the polymorphic wire layout strictly from PSK + epoch + direction.
func DerivePolyFormat(psk []byte, epochID uint32, direction byte) (PolyFormat, error) {
	var salt [5]byte
	binary.BigEndian.PutUint32(salt[:4], epochID)
	salt[4] = direction

	r := hkdf.New(sha256.New, psk, salt[:], []byte("valtis-ghost-poly-v1"))
	var pf PolyFormat
	pf.EpochID = epochID
	if _, err := io.ReadFull(r, pf.EpochSalt[:]); err != nil {
		return PolyFormat{}, err
	}

	// Deterministic Fisher-Yates permutation driven by EpochSalt bytes (zero static offsets).
	perm := [5]int{0, 1, 2, 3, 4}
	for i := 4; i > 0; i-- {
		j := int(pf.EpochSalt[i]) % (i + 1)
		perm[i], perm[j] = perm[j], perm[i]
	}
	pf.FieldOrder = perm
	return pf, nil
}

// SessionRegime tracks the active traffic phase for conditional shaping (matching HTTPS/HTTP3 bursts).
type SessionRegime int

const (
	RegimeInteractive SessionRegime = iota
	RegimeBurst
	RegimeIdle
)

// GMMShaper produces deterministic HTTPS/HTTP3-like packet sizes and regime-correlated IAT jitter
// from an explicit seed. Seed source: Config.Seed -> rand.New(rand.NewSource(seed)).
type GMMShaper struct {
	mu             sync.Mutex
	rng            *rand.Rand
	budget         float64
	mtu            int
	payloadBytes   int64
	paddingBytes   int64
	rotateBytesAt  int64
	regime         SessionRegime
	arTimingState  float64
	lastPayloadLen int
	staticRun      int
}

// NewGMMShaper creates a deterministic conditional shaper bounded by budget (<= 0.15).
func NewGMMShaper(seed int64, budget float64, mtu int) *GMMShaper {
	if budget < 0 {
		budget = 0
	}
	if budget > MaxPaddingBudget {
		budget = MaxPaddingBudget
	}
	if mtu < 576 {
		mtu = 1380
	}
	// Explicit deterministic PRNG seeded solely from config seed (Invariant #1).
	rng := rand.New(rand.NewSource(seed))
	// Non-fixed rotation byte threshold: 64 MiB + [0..32 MiB) deterministic per seed.
	rotBytes := int64(64<<20) + rng.Int63n(32<<20)
	return &GMMShaper{
		rng:           rng,
		budget:        budget,
		mtu:           mtu,
		rotateBytesAt: rotBytes,
		regime:        RegimeInteractive,
	}
}

// Regime returns the current Markov traffic regime.
func (g *GMMShaper) Regime() SessionRegime {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.regime
}

func (g *GMMShaper) advanceRegimeLocked(payloadLen int) {
	// Conditional Markov transition driven by observed payload size + seeded PRNG.
	u := g.rng.Float64()
	switch {
	case payloadLen >= 1000:
		if u < 0.80 {
			g.regime = RegimeBurst
		} else {
			g.regime = RegimeInteractive
		}
	case payloadLen < 160:
		if u < 0.55 {
			g.regime = RegimeIdle
		} else {
			g.regime = RegimeInteractive
		}
	default:
		if u < 0.70 {
			g.regime = RegimeInteractive
		} else if u < 0.85 {
			g.regime = RegimeBurst
		} else {
			g.regime = RegimeIdle
		}
	}
}

// SamplePadding returns a deterministic conditional padding length keeping cumulative padding <= budget.
// Payloads already inside a valid HTTPS/HTTP3 GMM mode receive zero mean-shifting inflation;
// only out-of-mode / dead-zone packets are shaped conditionally according to the active SessionRegime.
func (g *GMMShaper) SamplePadding(payloadLen int) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	if payloadLen < 0 {
		payloadLen = 0
	}
	g.payloadBytes += int64(payloadLen)
	g.advanceRegimeLocked(payloadLen)
	if g.budget <= 0 {
		return 0
	}
	maxFrame := g.mtu - 28 - wireNonceLen - wireHeaderLen - 16

	// Track consecutive constant-size runs (4+ packets within <= 2 bytes, e.g. fixed-size VoIP/keepalive).
	if g.lastPayloadLen > 0 && absInt(payloadLen-g.lastPayloadLen) <= 2 {
		g.staticRun++
	} else {
		g.staticRun = 0
	}
	g.lastPayloadLen = payloadLen

	// Conditional shaping rule:
	// 1. Always pad undersized packets (< 64B) up into the small HTTPS mode.
	// 2. Break true static-length runs (staticRun >= 3, i.e. 4+ consecutive constant-size packets)
	//    via conditional Markov-regime GMM targets.
	// 3. Organic HTTPS-range payloads without static clustering pass without histogram distortion.
	if payloadLen >= 64 && payloadLen <= maxFrame && g.staticRun < 3 {
		return 0
	}

	var target float64
	switch {
	case payloadLen < 64:
		target = 96 + g.rng.NormFloat64()*24
	case payloadLen < 420:
		if g.regime == RegimeInteractive || g.regime == RegimeBurst {
			target = 540 + g.rng.NormFloat64()*140
		} else {
			target = float64(payloadLen) + float64(4+g.rng.Intn(48))
		}
	default:
		target = 1260 + g.rng.NormFloat64()*85
	}
	if target < 64 {
		target = 64
	}
	if int(target) > maxFrame {
		target = float64(maxFrame)
	}

	desiredPad := int(target) - payloadLen
	if desiredPad <= 0 {
		desiredPad = 0
	}

	// Enforce hard cumulative budget <= g.budget (<= 15% throughput invariant).
	maxAllowedTotalPad := int64(math.Floor(float64(g.payloadBytes) * g.budget))
	remaining := maxAllowedTotalPad - g.paddingBytes
	if remaining <= 0 {
		return 0
	}
	if int64(desiredPad) > remaining {
		desiredPad = int(remaining)
	}
	if payloadLen+desiredPad > maxFrame {
		desiredPad = maxFrame - payloadLen
	}
	if desiredPad < 0 {
		desiredPad = 0
	}
	g.paddingBytes += int64(desiredPad)
	return desiredPad
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// SampleJitterMicros returns a deterministic AR(1) regime-correlated lognormal IAT (100..14000 us)
// matching the temporal autocorrelation of real HTTPS/HTTP3 flows against LSTM timing classifiers.
func (g *GMMShaper) SampleJitterMicros(queueDepth int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.budget <= 0 || queueDepth > 8 {
		return 0
	}
	// AR(1) temporal correlation (phi = 0.65) removes i.i.d. noise signature detected by LSTM head.
	const phi = 0.65
	g.arTimingState = phi*g.arTimingState + math.Sqrt(1-phi*phi)*g.rng.NormFloat64()

	mu := 0.80
	switch g.regime {
	case RegimeBurst:
		mu = 0.55
	case RegimeIdle:
		mu = 1.05
	}
	ms := math.Exp(mu + 0.45*g.arTimingState)
	if ms < 0.1 {
		ms = 0.1
	}
	if ms > 14.0 {
		ms = 14.0
	}
	return int(ms * 1000)
}

// FillDeterministicPadding fills buf deterministically from the session PRNG.
func (g *GMMShaper) FillDeterministicPadding(buf []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := range buf {
		buf[i] = byte(g.rng.Intn(256))
	}
}

// OverheadRatio returns current cumulative padding / payload ratio.
func (g *GMMShaper) OverheadRatio() float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.payloadBytes == 0 {
		return 0
	}
	return float64(g.paddingBytes) / float64(g.payloadBytes)
}

// RotationByteThreshold returns the non-fixed per-session ratchet byte threshold.
func (g *GMMShaper) RotationByteThreshold() int64 {
	return g.rotateBytesAt
}

// SelectSNIDonor chooses an SNI donor hostname deterministically from Config.Seed.
func SelectSNIDonor(donors []string, seed int64, attempt int) string {
	if len(donors) == 0 {
		return "www.microsoft.com"
	}
	rng := rand.New(rand.NewSource(seed + int64(attempt)*7919))
	return donors[rng.Intn(len(donors))]
}

// ComputeCamouflageAuthTag creates the 16-byte time-bucketed HMAC token embedded in ClientHello.
func ComputeCamouflageAuthTag(psk, clientEphemeralPub []byte, unixSec int64, sniDonor string) [16]byte {
	bucket := unixSec / 30
	var bbuf [8]byte
	binary.BigEndian.PutUint64(bbuf[:], uint64(bucket))

	mac := hmac.New(sha256.New, psk)
	mac.Write(clientEphemeralPub)
	mac.Write(bbuf[:])
	mac.Write([]byte(sniDonor))
	sum := mac.Sum(nil)

	var tag [16]byte
	copy(tag[:], sum[:16])
	return tag
}

// VerifyCamouflageAuthTag validates the 16-byte token across {now-1, now, now+1} 30s buckets in constant time.
func VerifyCamouflageAuthTag(psk, clientEphemeralPub []byte, tag []byte, unixSec int64, sniDonor string) bool {
	if len(tag) != 16 || len(clientEphemeralPub) != 32 {
		return false
	}
	for _, delta := range []int64{-30, 0, 30} {
		expected := ComputeCamouflageAuthTag(psk, clientEphemeralPub, unixSec+delta, sniDonor)
		if hmac.Equal(expected[:], tag) {
			return true
		}
	}
	return false
}

// HandshakeHello is the 48-byte authenticated camouflage payload (16B auth_tag || 32B masked E_c).
type HandshakeHello struct {
	AuthTag     [16]byte
	MaskedPub   [32]byte
	ClientPriv  *ecdh.PrivateKey
	SNIDonor    string
	TimestampAt int64
}

// generateX25519Key reads 32 bytes directly from r to avoid Go's non-deterministic randutil.MaybeReadByte.
func generateX25519Key(r io.Reader) (*ecdh.PrivateKey, error) {
	var raw [32]byte
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPrivateKey(raw[:])
}

// BuildClientHello creates a deterministic-seed-compatible ephemeral X25519 ClientHello token.
// Pass a deterministic io.Reader (e.g. from rand.New(rand.NewSource(seed))) in determinism tests,
// or crypto/rand.Reader in production.
func BuildClientHello(rngReader io.Reader, psk []byte, sniDonor string, unixSec int64) (*HandshakeHello, []byte, error) {
	priv, err := generateX25519Key(rngReader)
	if err != nil {
		return nil, nil, err
	}
	pub := priv.PublicKey().Bytes()
	tag := ComputeCamouflageAuthTag(psk, pub, unixSec, sniDonor)

	maskR := hkdf.New(sha256.New, psk, tag[:], []byte("valtis-ghost-ec-mask-v1"))
	var mask [32]byte
	if _, err := io.ReadFull(maskR, mask[:]); err != nil {
		return nil, nil, err
	}

	var masked [32]byte
	for i := 0; i < 32; i++ {
		masked[i] = pub[i] ^ mask[i]
	}

	wire := make([]byte, 48)
	copy(wire[:16], tag[:])
	copy(wire[16:], masked[:])

	return &HandshakeHello{
		AuthTag:     tag,
		MaskedPub:   masked,
		ClientPriv:  priv,
		SNIDonor:    sniDonor,
		TimestampAt: unixSec,
	}, wire, nil
}

// ParseClientHello unmasks E_c and verifies the short-lived camouflage HMAC token.
// Returns (nil, false) for unauthenticated active probes so the server redirects to SNI donor.
func ParseClientHello(wire []byte, psk []byte, sniDonor string, unixSec int64) ([]byte, bool) {
	if len(wire) < 48 {
		return nil, false
	}
	tag := wire[:16]
	masked := wire[16:48]

	maskR := hkdf.New(sha256.New, psk, tag, []byte("valtis-ghost-ec-mask-v1"))
	var mask [32]byte
	if _, err := io.ReadFull(maskR, mask[:]); err != nil {
		return nil, false
	}
	pub := make([]byte, 32)
	for i := 0; i < 32; i++ {
		pub[i] = masked[i] ^ mask[i]
	}
	if !VerifyCamouflageAuthTag(psk, pub, tag, unixSec, sniDonor) {
		return nil, false
	}
	return pub, true
}

// Session holds active AEAD keys, PFS ratchet state, polymorphic format, and GMM shaper.
type Session struct {
	mu           sync.Mutex
	psk          []byte
	chainKey     [32]byte
	aead         cipher.AEAD
	preferAESGCM bool
	poly         PolyFormat
	shaper       *GMMShaper
	txCounter    uint64
	direction    byte
}

// NewClientSession derives master and epoch 0 keys from X25519(e_c, S_s) || X25519(e_c, E_s) || PSK.
func NewClientSession(clientPriv *ecdh.PrivateKey, serverStaticPub, serverEphemeralPub, psk []byte, seed int64, budget float64, mtu int, preferAESGCM bool) (*Session, error) {
	sPub, err := ecdh.X25519().NewPublicKey(serverStaticPub)
	if err != nil {
		return nil, fmt.Errorf("ghost: invalid server static pubkey: %w", err)
	}
	ePub, err := ecdh.X25519().NewPublicKey(serverEphemeralPub)
	if err != nil {
		return nil, fmt.Errorf("ghost: invalid server ephemeral pubkey: %w", err)
	}
	ss1, err := clientPriv.ECDH(sPub)
	if err != nil {
		return nil, err
	}
	ss2, err := clientPriv.ECDH(ePub)
	if err != nil {
		return nil, err
	}
	return initSessionFromSecrets(ss1, ss2, psk, seed, budget, mtu, preferAESGCM, 0x01)
}

// NewServerSession derives matching master and epoch 0 keys on the server side.
func NewServerSession(serverStaticPriv, serverEphemeralPriv *ecdh.PrivateKey, clientEphemeralPub, psk []byte, seed int64, budget float64, mtu int, preferAESGCM bool) (*Session, error) {
	cPub, err := ecdh.X25519().NewPublicKey(clientEphemeralPub)
	if err != nil {
		return nil, fmt.Errorf("ghost: invalid client ephemeral pubkey: %w", err)
	}
	ss1, err := serverStaticPriv.ECDH(cPub)
	if err != nil {
		return nil, err
	}
	ss2, err := serverEphemeralPriv.ECDH(cPub)
	if err != nil {
		return nil, err
	}
	return initSessionFromSecrets(ss1, ss2, psk, seed, budget, mtu, preferAESGCM, 0x02)
}

func initSessionFromSecrets(ss1, ss2, psk []byte, seed int64, budget float64, mtu int, preferAESGCM bool, direction byte) (*Session, error) {
	ikm := make([]byte, 0, len(ss1)+len(ss2)+len(psk))
	ikm = append(ikm, ss1...)
	ikm = append(ikm, ss2...)
	ikm = append(ikm, psk...)

	r := hkdf.New(sha256.New, ikm, nil, []byte("valtis-ghost-hs-v1"))
	var chainKey [32]byte
	var msgKey [32]byte
	if _, err := io.ReadFull(r, chainKey[:]); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(r, msgKey[:]); err != nil {
		return nil, err
	}

	aead, err := makeAEAD(msgKey[:], preferAESGCM)
	if err != nil {
		return nil, err
	}
	poly, err := DerivePolyFormat(psk, 0, 0x00)
	if err != nil {
		return nil, err
	}
	pskCopy := make([]byte, len(psk))
	copy(pskCopy, psk)

	return &Session{
		psk:          pskCopy,
		chainKey:     chainKey,
		aead:         aead,
		preferAESGCM: preferAESGCM,
		poly:         poly,
		shaper:       NewGMMShaper(seed, budget, mtu),
		direction:    direction,
	}, nil
}

func makeAEAD(key []byte, preferAESGCM bool) (cipher.AEAD, error) {
	if preferAESGCM {
		blk, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		return cipher.NewGCM(blk)
	}
	return chacha20poly1305.New(key)
}

// Ratchet advances the PFS chain key and rotates polymorphic epoch formatting (epoch_id + 1).
func (s *Session) Ratchet() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	r := hkdf.New(sha256.New, s.chainKey[:], nil, []byte("valtis-ghost-ratchet-v1"))
	var nextChain, nextMsg [32]byte
	if _, err := io.ReadFull(r, nextChain[:]); err != nil {
		return err
	}
	if _, err := io.ReadFull(r, nextMsg[:]); err != nil {
		return err
	}
	aead, err := makeAEAD(nextMsg[:], s.preferAESGCM)
	if err != nil {
		return err
	}
	nextEpoch := s.poly.EpochID + 1
	poly, err := DerivePolyFormat(s.psk, nextEpoch, 0x00)
	if err != nil {
		return err
	}

	// Zeroize previous chain key material.
	for i := range s.chainKey {
		s.chainKey[i] = 0
	}
	s.chainKey = nextChain
	s.aead = aead
	s.poly = poly
	s.txCounter = 0
	return nil
}

// SealFrame encodes, pads (GMM <= 15%), masks polymorphic header, and AEAD-encrypts one wire packet.
func (s *Session) SealFrame(frameType byte, streamID uint16, payload []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(payload) > 65535 {
		return nil, errors.New("ghost: payload exceeds 65535 bytes")
	}
	padLen := s.shaper.SamplePadding(len(payload))

	var nonce [wireNonceLen]byte
	binary.BigEndian.PutUint32(nonce[:4], s.poly.EpochID)
	s.txCounter++
	binary.BigEndian.PutUint64(nonce[4:], s.txCounter)

	hdr := encodePolyHeader(s.poly, frameType, streamID, uint16(len(payload)), uint16(padLen), 0x00, nonce[:])

	plain := make([]byte, len(payload)+padLen)
	copy(plain, payload)
	if padLen > 0 {
		s.shaper.FillDeterministicPadding(plain[len(payload):])
	}

	ct := s.aead.Seal(nil, nonce[:], plain, hdr[:])

	maskedNonce := maskWireNonce(s.poly.EpochSalt[:], ct[len(ct)-16:], nonce[:])
	wire := make([]byte, wireNonceLen+wireHeaderLen+len(ct))
	copy(wire[:wireNonceLen], maskedNonce[:])
	copy(wire[wireNonceLen:wireNonceLen+wireHeaderLen], hdr[:])
	copy(wire[wireNonceLen+wireHeaderLen:], ct)
	return wire, nil
}

// OpenFrame unmasks the wire nonce and polymorphic header, verifies AEAD tag, and strips GMM padding.
func (s *Session) OpenFrame(wire []byte) (frameType byte, streamID uint16, payload []byte, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(wire) < wireNonceLen+wireHeaderLen+16 {
		return 0, 0, nil, errors.New("ghost: short frame")
	}
	maskedNonce := wire[:wireNonceLen]
	hdr := wire[wireNonceLen : wireNonceLen+wireHeaderLen]
	ct := wire[wireNonceLen+wireHeaderLen:]

	nonce := maskWireNonce(s.poly.EpochSalt[:], ct[len(ct)-16:], maskedNonce)
	plain, err := s.aead.Open(nil, nonce[:], ct, hdr)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("ghost: aead authentication failed: %w", err)
	}

	ft, sid, plen, padLen, _ := decodePolyHeader(s.poly, hdr, nonce[:])
	if int(plen)+int(padLen) != len(plain) {
		return 0, 0, nil, errors.New("ghost: frame length integrity mismatch")
	}
	out := make([]byte, plen)
	copy(out, plain[:plen])
	return ft, sid, out, nil
}

// maskWireNonce applies QUIC-style AEAD-tag-keyed masking so wire[0:12] exposes zero
// static bytes (hiding epochID and low counter bytes from passive DPI inspection).
func maskWireNonce(epochSalt, aeadTag, in []byte) [wireNonceLen]byte {
	mac := hmac.New(sha256.New, epochSalt)
	mac.Write([]byte("valtis-ghost-nonce-mask-v1"))
	mac.Write(aeadTag)
	sum := mac.Sum(nil)
	var out [wireNonceLen]byte
	for i := 0; i < wireNonceLen; i++ {
		out[i] = in[i] ^ sum[i]
	}
	return out
}

// Shaper returns the deterministic session shaper for telemetry/budget inspection.
func (s *Session) Shaper() *GMMShaper {
	return s.shaper
}

func encodePolyHeader(pf PolyFormat, frameType byte, streamID, payloadLen, padLen uint16, flags byte, nonce []byte) [wireHeaderLen]byte {
	var raw [wireHeaderLen]byte
	// Pack logical fields in per-epoch permuted order.
	off := 0
	for _, slot := range pf.FieldOrder {
		switch slot {
		case 0:
			raw[off] = frameType
			off++
		case 1:
			binary.BigEndian.PutUint16(raw[off:off+2], streamID)
			off += 2
		case 2:
			binary.BigEndian.PutUint16(raw[off:off+2], payloadLen)
			off += 2
		case 3:
			binary.BigEndian.PutUint16(raw[off:off+2], padLen)
			off += 2
		case 4:
			raw[off] = flags
			off++
		}
	}
	maskHeaderInPlace(pf.EpochSalt[:], nonce, raw[:])
	return raw
}

func decodePolyHeader(pf PolyFormat, masked []byte, nonce []byte) (frameType byte, streamID, payloadLen, padLen uint16, flags byte) {
	var raw [wireHeaderLen]byte
	copy(raw[:], masked)
	maskHeaderInPlace(pf.EpochSalt[:], nonce, raw[:])

	off := 0
	for _, slot := range pf.FieldOrder {
		switch slot {
		case 0:
			frameType = raw[off]
			off++
		case 1:
			streamID = binary.BigEndian.Uint16(raw[off : off+2])
			off += 2
		case 2:
			payloadLen = binary.BigEndian.Uint16(raw[off : off+2])
			off += 2
		case 3:
			padLen = binary.BigEndian.Uint16(raw[off : off+2])
			off += 2
		case 4:
			flags = raw[off]
			off++
		}
	}
	return frameType, streamID, payloadLen, padLen, flags
}

func maskHeaderInPlace(epochSalt, nonce, hdr []byte) {
	c, err := chacha20.NewUnauthenticatedCipher(epochSalt, nonce)
	if err != nil {
		return
	}
	c.XORKeyStream(hdr, hdr)
}
