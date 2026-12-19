package genup

import (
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

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	FrameData   byte = 0x01
	FrameMutate byte = 0x02
	FrameProbe  byte = 0x03
	FrameClose  byte = 0x04

	wireNonceLen  = 12
	wireHeaderLen = 8
	helloWireLen  = 48
)

// ChameleonFormat holds a per-epoch, per-mutation HKDF-derived polymorphic wire layout.
// Zero fixed magic bytes appear on the wire; both nonce and header are cryptographically masked.
type ChameleonFormat struct {
	EpochID     uint32
	MutationGen uint32
	EpochSalt   [32]byte
	MaskKey     [32]byte
	FieldOrder  [5]int // Permutation of [frameType, streamID, payloadLen, padLen, flags]
}

// DeriveChameleonFormat derives deterministic polymorphic wire framing from PSK + epoch + mutationGen.
func DeriveChameleonFormat(psk []byte, epochID, mutationGen uint32) (ChameleonFormat, error) {
	var salt [8]byte
	binary.BigEndian.PutUint32(salt[:4], epochID)
	binary.BigEndian.PutUint32(salt[4:], mutationGen)

	r := hkdf.New(sha256.New, psk, salt[:], []byte("valtis-genup-chameleon-v1"))
	var cf ChameleonFormat
	cf.EpochID = epochID
	cf.MutationGen = mutationGen
	if _, err := io.ReadFull(r, cf.EpochSalt[:]); err != nil {
		return ChameleonFormat{}, err
	}
	if _, err := io.ReadFull(r, cf.MaskKey[:]); err != nil {
		return ChameleonFormat{}, err
	}

	perm := [5]int{0, 1, 2, 3, 4}
	for i := 4; i > 0; i-- {
		j := int(cf.EpochSalt[i]) % (i + 1)
		perm[i], perm[j] = perm[j], perm[i]
	}
	cf.FieldOrder = perm
	return cf, nil
}

// SessionRegime tracks traffic dynamics for UPGen adaptive shaping.
type SessionRegime int

const (
	RegimeInteractive SessionRegime = iota
	RegimeBurst
	RegimeIdle
)

// UPGenShaper implements deterministic Unrecognized-Encrypted-Protocol shaping (sizes + AR(1) IAT).
// Seed source: Config.Seed -> rand.New(rand.NewSource(seed)) (Invariant #1, strictly deterministic).
type UPGenShaper struct {
	mu             sync.Mutex
	rng            *rand.Rand
	budget         float64
	mtu            int
	profile        string
	payloadBytes   int64
	paddingBytes   int64
	regime         SessionRegime
	arTimingState  float64
	lastPayloadLen int
	staticRun      int
}

// NewUPGenShaper creates a deterministic UPGen shaper bounded strictly by budget <= 15%.
func NewUPGenShaper(seed int64, budget float64, mtu int, profile string) *UPGenShaper {
	if budget < 0 {
		budget = 0
	}
	if budget > MaxPaddingBudget {
		budget = MaxPaddingBudget
	}
	if mtu < 576 {
		mtu = DefaultMTU
	}
	if profile == "" {
		profile = "adaptive"
	}
	// Deterministic PRNG seeded solely from explicit Config.Seed.
	rng := rand.New(rand.NewSource(seed))
	return &UPGenShaper{
		rng:     rng,
		budget:  budget,
		mtu:     mtu,
		profile: profile,
		regime:  RegimeInteractive,
	}
}

func (u *UPGenShaper) advanceRegimeLocked(payloadLen int) {
	r := u.rng.Float64()
	switch {
	case payloadLen >= 1000:
		if r < 0.80 {
			u.regime = RegimeBurst
		} else {
			u.regime = RegimeInteractive
		}
	case payloadLen < 160:
		if r < 0.55 {
			u.regime = RegimeIdle
		} else {
			u.regime = RegimeInteractive
		}
	default:
		if r < 0.70 {
			u.regime = RegimeInteractive
		} else if r < 0.85 {
			u.regime = RegimeBurst
		} else {
			u.regime = RegimeIdle
		}
	}
}

// SamplePadding shapes undersized control frames and constant-size streams without distorting organic HTTPS flows.
func (u *UPGenShaper) SamplePadding(payloadLen int) int {
	u.mu.Lock()
	defer u.mu.Unlock()

	if payloadLen < 0 {
		payloadLen = 0
	}
	u.payloadBytes += int64(payloadLen)
	u.advanceRegimeLocked(payloadLen)
	if u.budget <= 0 {
		return 0
	}

	diff := payloadLen - u.lastPayloadLen
	if diff < 0 {
		diff = -diff
	}
	if u.lastPayloadLen > 0 && diff <= 2 {
		u.staticRun++
	} else {
		u.staticRun = 0
	}
	u.lastPayloadLen = payloadLen

	maxTotalPad := int64(math.Floor(float64(u.payloadBytes) * u.budget))
	remaining := maxTotalPad - u.paddingBytes
	if remaining <= 0 {
		return 0
	}

	maxFrame := u.mtu - 64
	if maxFrame < 512 {
		maxFrame = 512
	}

	needShape := payloadLen < 64 || u.staticRun >= 3
	if !needShape {
		return 0
	}

	var target int
	if payloadLen < 64 {
		target = 72 + u.rng.Intn(48)
	} else {
		// Break constant-size packet bursts across organic HTTPS/DTLS size modes.
		r := u.rng.Float64()
		switch {
		case r < 0.45:
			target = payloadLen + 16 + u.rng.Intn(96)
		case r < 0.80:
			target = payloadLen + 96 + u.rng.Intn(192)
		default:
			target = payloadLen + 220 + u.rng.Intn(220)
		}
	}
	if target > maxFrame {
		target = maxFrame
	}
	pad := target - payloadLen
	if pad <= 0 {
		return 0
	}
	if int64(pad) > remaining {
		pad = int(remaining)
	}
	u.paddingBytes += int64(pad)
	return pad
}

// SampleJitterMicros returns AR(1)-correlated lognormal inter-arrival jitter matching HTTPS/HTTP3 flows.
func (u *UPGenShaper) SampleJitterMicros(queueDepth int) int {
	u.mu.Lock()
	defer u.mu.Unlock()

	if u.budget <= 0 || queueDepth > 8 {
		return 0
	}
	const phi = 0.65
	u.arTimingState = phi*u.arTimingState + math.Sqrt(1-phi*phi)*u.rng.NormFloat64()

	mu := 0.80
	switch u.regime {
	case RegimeBurst:
		mu = 0.55
	case RegimeIdle:
		mu = 1.05
	}
	ms := math.Exp(mu + 0.45*u.arTimingState)
	if ms < 0.1 {
		ms = 0.1
	}
	if ms > 14.0 {
		ms = 14.0
	}
	return int(ms * 1000)
}

// FillDeterministicPadding fills high-entropy pseudorandom bytes derived from the seeded PRNG.
func (u *UPGenShaper) FillDeterministicPadding(dst []byte) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i := range dst {
		dst[i] = byte(u.rng.Intn(256))
	}
}

// OverheadRatio reports cumulative paddingBytes / payloadBytes.
func (u *UPGenShaper) OverheadRatio() float64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.payloadBytes == 0 {
		return 0
	}
	return float64(u.paddingBytes) / float64(u.payloadBytes)
}

// ShannonEntropy calculates Shannon entropy in bits/byte [0..8] for UPGen payload inspection.
func ShannonEntropy(data []byte) float64 {
	if len(data) == 0 {
		return 0
	}
	var counts [256]int
	for _, b := range data {
		counts[b]++
	}
	n := float64(len(data))
	var ent float64
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		ent -= p * math.Log2(p)
	}
	return ent
}

// ClientHello holds the ephemeral X25519 key and 48-byte zero-magic handshake message.
type ClientHello struct {
	ClientPriv *ecdh.PrivateKey
	EpochSlot  int64
}

// GenerateX25519Key generates a deterministic X25519 private key directly from rng
// (avoiding Go stdlib randutil.MaybeReadByte non-determinism for seeded tests).
func GenerateX25519Key(rng io.Reader) (*ecdh.PrivateKey, error) {
	var raw [32]byte
	if _, err := io.ReadFull(rng, raw[:]); err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPrivateKey(raw[:])
}

// BuildClientHello creates a 48-byte active-probing-resistant GenUp ClientHello:
// [32B X25519 client ephemeral public key || 16B HMAC-SHA256(PSK, "valtis-genup-hello-v1" || donor || epochSlot || pub)].
func BuildClientHello(rng io.Reader, psk []byte, sniDonor string, nowUnix int64) (*ClientHello, []byte, error) {
	if len(psk) < 16 {
		return nil, nil, errors.New("genup: psk too short")
	}
	priv, err := GenerateX25519Key(rng)
	if err != nil {
		return nil, nil, err
	}
	pub := priv.PublicKey().Bytes()
	slot := nowUnix / 30 // 30-second anti-replay window
	tag := computeHelloTag(psk, sniDonor, slot, pub)

	wire := make([]byte, helloWireLen)
	copy(wire[:32], pub)
	copy(wire[32:], tag)
	return &ClientHello{ClientPriv: priv, EpochSlot: slot}, wire, nil
}

// ParseClientHello authenticates a 48-byte GenUp ClientHello within +/- 1 epoch slot (60s drift).
func ParseClientHello(wire, psk []byte, sniDonor string, nowUnix int64) ([]byte, bool) {
	if len(wire) != helloWireLen || len(psk) < 16 {
		return nil, false
	}
	pub := wire[:32]
	gotTag := wire[32:]
	baseSlot := nowUnix / 30
	for _, delta := range []int64{0, -1, 1} {
		want := computeHelloTag(psk, sniDonor, baseSlot+delta, pub)
		if hmac.Equal(gotTag, want) {
			cp := make([]byte, 32)
			copy(cp, pub)
			return cp, true
		}
	}
	return nil, false
}

func computeHelloTag(psk []byte, sniDonor string, slot int64, pub []byte) []byte {
	mac := hmac.New(sha256.New, psk)
	mac.Write([]byte("valtis-genup-hello-v1"))
	mac.Write([]byte(sniDonor))
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], uint64(slot))
	mac.Write(sb[:])
	mac.Write(pub)
	return mac.Sum(nil)[:16]
}

// SelectSNIDonor chooses an SNI donor deterministically from seed + mutationGen + attempt.
func SelectSNIDonor(donors []string, seed int64, mutationGen uint32, attempt int) string {
	if len(donors) == 0 {
		return "www.microsoft.com"
	}
	r := rand.New(rand.NewSource(seed ^ int64(mutationGen)*1315423911 ^ int64(attempt)*2654435761))
	return donors[r.Intn(len(donors))]
}

// AdaptiveController manages GenUp's live mutation, transport rotation (UDP -> TCP -> TLS),
// and fallback ladder (GenUp -> GHOST -> ANCHOR -> APEX -> Cascade).
type AdaptiveController struct {
	mu               sync.Mutex
	transports       []TransportMode
	transportIdx     int
	fallbackChain    []string
	fallbackIdx      int
	triggerDrops     int
	consecutiveDrops int
	mutationGen      uint32
}

// NewAdaptiveController initializes the adaptive transport & fallback controller.
func NewAdaptiveController(initial TransportMode, triggerDrops int, fallbackChain []string) *AdaptiveController {
	if triggerDrops <= 0 {
		triggerDrops = DefaultTriggerDrops
	}
	chain := append([]string(nil), fallbackChain...)
	if len(chain) == 0 {
		chain = append([]string(nil), DefaultFallbackLadder...)
	}
	order := []TransportMode{TransportUDP, TransportTCP, TransportTLS}
	idx := 0
	switch initial {
	case TransportTCP:
		idx = 1
	case TransportTLS:
		idx = 2
	}
	return &AdaptiveController{
		transports:    order,
		transportIdx:  idx,
		fallbackChain: chain,
		fallbackIdx:   0,
		triggerDrops:  triggerDrops,
	}
}

// ActiveTransport returns the currently selected carrier transport.
func (a *AdaptiveController) ActiveTransport() TransportMode {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.transports[a.transportIdx]
}

// ActiveProtocol returns the currently selected protocol along the fallback ladder.
func (a *AdaptiveController) ActiveProtocol() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fallbackChain[a.fallbackIdx]
}

// MutationGen returns how many times Chameleon framing has mutated in this session.
func (a *AdaptiveController) MutationGen() uint32 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mutationGen
}

// RecordSuccess resets consecutive drop counters.
func (a *AdaptiveController) RecordSuccess() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.consecutiveDrops = 0
}

// RecordDrop records a packet drop / DPI reset and escalates deterministically:
// 1. Mutate Chameleon wire format first.
// 2. Rotate transport UDP -> TCP -> TLS.
// 3. Step down fallback ladder GenUp -> GHOST -> ANCHOR -> APEX -> Cascade.
// Returns (actionTaken, activeTransport, activeProtocol).
func (a *AdaptiveController) RecordDrop() (string, TransportMode, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.consecutiveDrops++
	if a.consecutiveDrops < a.triggerDrops {
		return "observe", a.transports[a.transportIdx], a.fallbackChain[a.fallbackIdx]
	}
	a.consecutiveDrops = 0
	a.mutationGen++

	// First mutate format while staying on current transport once, then escalate transport UDP -> TCP -> TLS.
	if a.mutationGen == 1 {
		return "mutate_format", a.transports[a.transportIdx], a.fallbackChain[a.fallbackIdx]
	}
	if a.transportIdx+1 < len(a.transports) {
		a.transportIdx++
		return "rotate_transport", a.transports[a.transportIdx], a.fallbackChain[a.fallbackIdx]
	}
	if a.fallbackIdx+1 < len(a.fallbackChain) {
		a.fallbackIdx++
		return "fallback_protocol", a.transports[a.transportIdx], a.fallbackChain[a.fallbackIdx]
	}
	return "exhausted", a.transports[a.transportIdx], a.fallbackChain[a.fallbackIdx]
}

// Session holds active Chameleon + UDPN + UPGen cryptographic state for one GenUp link.
type Session struct {
	mu        sync.Mutex
	psk       []byte
	chainKey  [32]byte
	aead      cipher.AEAD
	chameleon ChameleonFormat
	shaper    *UPGenShaper
	txCounter uint64
}

// NewClientSession derives the GenUp client session using X25519 + HKDF-SHA256 + ChaCha20-Poly1305.
func NewClientSession(clientPriv *ecdh.PrivateKey, serverStaticPub, psk []byte, seed int64, budget float64, mtu int, profile string) (*Session, error) {
	pubKey, err := ecdh.X25519().NewPublicKey(serverStaticPub)
	if err != nil {
		return nil, fmt.Errorf("genup: invalid server public key: %w", err)
	}
	shared, err := clientPriv.ECDH(pubKey)
	if err != nil {
		return nil, fmt.Errorf("genup: x25519 ecdh failed: %w", err)
	}
	return newSession(shared, psk, seed, budget, mtu, profile)
}

// NewServerSession derives the matching GenUp server session.
func NewServerSession(serverPriv *ecdh.PrivateKey, clientEphPub, psk []byte, seed int64, budget float64, mtu int, profile string) (*Session, error) {
	pubKey, err := ecdh.X25519().NewPublicKey(clientEphPub)
	if err != nil {
		return nil, fmt.Errorf("genup: invalid client public key: %w", err)
	}
	shared, err := serverPriv.ECDH(pubKey)
	if err != nil {
		return nil, fmt.Errorf("genup: x25519 ecdh failed: %w", err)
	}
	return newSession(shared, psk, seed, budget, mtu, profile)
}

func newSession(shared, psk []byte, seed int64, budget float64, mtu int, profile string) (*Session, error) {
	if len(psk) < 16 {
		return nil, errors.New("genup: psk too short")
	}
	r := hkdf.New(sha256.New, shared, psk, []byte("valtis-genup-session-v1"))
	var chainKey, msgKey [32]byte
	if _, err := io.ReadFull(r, chainKey[:]); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(r, msgKey[:]); err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.New(msgKey[:])
	if err != nil {
		return nil, err
	}
	cf, err := DeriveChameleonFormat(psk, 0, 0)
	if err != nil {
		return nil, err
	}
	pskCopy := make([]byte, len(psk))
	copy(pskCopy, psk)
	return &Session{
		psk:       pskCopy,
		chainKey:  chainKey,
		aead:      aead,
		chameleon: cf,
		shaper:    NewUPGenShaper(seed, budget, mtu, profile),
	}, nil
}

// Shaper returns the deterministic UPGen shaper for telemetry and ML-sim evaluation.
func (s *Session) Shaper() *UPGenShaper {
	return s.shaper
}

// MutateFormat advances MutationGen and re-derives the Chameleon polymorphic wire layout on the fly.
func (s *Session) MutateFormat() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	nextGen := s.chameleon.MutationGen + 1
	cf, err := DeriveChameleonFormat(s.psk, s.chameleon.EpochID, nextGen)
	if err != nil {
		return err
	}
	s.chameleon = cf
	return nil
}

// Ratchet advances the PFS chain key, increments epochID, and rotates Chameleon framing.
func (s *Session) Ratchet() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := hkdf.New(sha256.New, s.chainKey[:], nil, []byte("valtis-genup-ratchet-v1"))
	var nextChain, nextMsg [32]byte
	if _, err := io.ReadFull(r, nextChain[:]); err != nil {
		return err
	}
	if _, err := io.ReadFull(r, nextMsg[:]); err != nil {
		return err
	}
	aead, err := chacha20poly1305.New(nextMsg[:])
	if err != nil {
		return err
	}
	cf, err := DeriveChameleonFormat(s.psk, s.chameleon.EpochID+1, s.chameleon.MutationGen)
	if err != nil {
		return err
	}
	for i := range s.chainKey {
		s.chainKey[i] = 0
	}
	s.chainKey = nextChain
	s.aead = aead
	s.chameleon = cf
	s.txCounter = 0
	return nil
}

// SealFrame applies UPGen shaping, Chameleon polymorphic header permutation, AEAD encryption,
// and tag-keyed wire nonce masking (zero static bytes at any header offset).
func (s *Session) SealFrame(frameType byte, streamID uint16, payload []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(payload) > 65535 {
		return nil, errors.New("genup: payload exceeds 65535 bytes")
	}
	padLen := s.shaper.SamplePadding(len(payload))

	var rawNonce [wireNonceLen]byte
	binary.BigEndian.PutUint32(rawNonce[:4], s.chameleon.EpochID)
	s.txCounter++
	binary.BigEndian.PutUint64(rawNonce[4:], s.txCounter)

	hdr := encodeChameleonHeader(s.chameleon, frameType, streamID, uint16(len(payload)), uint16(padLen), 0x00, rawNonce[:])

	plain := make([]byte, len(payload)+padLen)
	copy(plain, payload)
	if padLen > 0 {
		s.shaper.FillDeterministicPadding(plain[len(payload):])
	}

	ct := s.aead.Seal(nil, rawNonce[:], plain, hdr[:])
	maskedNonce := maskGenUpNonce(s.chameleon.MaskKey[:], ct[len(ct)-16:], rawNonce[:])

	wire := make([]byte, wireNonceLen+wireHeaderLen+len(ct))
	copy(wire[:wireNonceLen], maskedNonce[:])
	copy(wire[wireNonceLen:wireNonceLen+wireHeaderLen], hdr[:])
	copy(wire[wireNonceLen+wireHeaderLen:], ct)
	return wire, nil
}

// OpenFrame unmasks wire nonce + Chameleon header, verifies ChaCha20-Poly1305 AEAD, and strips UPGen padding.
func (s *Session) OpenFrame(wire []byte) (frameType byte, streamID uint16, payload []byte, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(wire) < wireNonceLen+wireHeaderLen+16 {
		return 0, 0, nil, errors.New("genup: short frame")
	}
	maskedNonce := wire[:wireNonceLen]
	hdr := wire[wireNonceLen : wireNonceLen+wireHeaderLen]
	ct := wire[wireNonceLen+wireHeaderLen:]

	rawNonce := maskGenUpNonce(s.chameleon.MaskKey[:], ct[len(ct)-16:], maskedNonce)
	plain, err := s.aead.Open(nil, rawNonce[:], ct, hdr)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("genup: aead auth failed: %w", err)
	}

	ft, sid, plen, padLen, _ := decodeChameleonHeader(s.chameleon, hdr, rawNonce[:])
	if int(plen)+int(padLen) != len(plain) {
		return 0, 0, nil, errors.New("genup: frame length mismatch")
	}
	out := make([]byte, plen)
	copy(out, plain[:plen])
	return ft, sid, out, nil
}

func maskGenUpNonce(maskKey, aeadTag, in []byte) [wireNonceLen]byte {
	mac := hmac.New(sha256.New, maskKey)
	mac.Write([]byte("valtis-genup-nonce-mask-v1"))
	mac.Write(aeadTag)
	sum := mac.Sum(nil)
	var out [wireNonceLen]byte
	for i := 0; i < wireNonceLen; i++ {
		out[i] = in[i] ^ sum[i]
	}
	return out
}

func encodeChameleonHeader(cf ChameleonFormat, frameType byte, streamID, payloadLen, padLen uint16, flags byte, rawNonce []byte) [wireHeaderLen]byte {
	var raw [wireHeaderLen]byte
	off := 0
	for _, slot := range cf.FieldOrder {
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
	ks := headerKeystream(cf.EpochSalt[:], rawNonce)
	var masked [wireHeaderLen]byte
	for i := 0; i < wireHeaderLen; i++ {
		masked[i] = raw[i] ^ ks[i]
	}
	return masked
}

func decodeChameleonHeader(cf ChameleonFormat, masked, rawNonce []byte) (frameType byte, streamID, payloadLen, padLen uint16, flags byte) {
	ks := headerKeystream(cf.EpochSalt[:], rawNonce)
	var raw [wireHeaderLen]byte
	for i := 0; i < wireHeaderLen; i++ {
		raw[i] = masked[i] ^ ks[i]
	}
	off := 0
	for _, slot := range cf.FieldOrder {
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
	return
}

func headerKeystream(epochSalt, rawNonce []byte) [wireHeaderLen]byte {
	mac := hmac.New(sha256.New, epochSalt)
	mac.Write([]byte("valtis-genup-hdr-v1"))
	mac.Write(rawNonce)
	sum := mac.Sum(nil)
	var out [wireHeaderLen]byte
	copy(out[:], sum[:wireHeaderLen])
	return out
}
