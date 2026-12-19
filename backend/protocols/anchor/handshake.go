package anchor

import (
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"sync"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	FrameData       byte = 0x01
	FrameKeepAlive  byte = 0x02
	FrameMigrateReq byte = 0x03
	FrameMigrateAck byte = 0x04
	FrameClose      byte = 0x05

	noiseProtocolName = "Noise_NK_25519_ChaChaPoly_SHA256"
)

// KeepAliveScheduler produces non-clustered uniform keep-alive intervals strictly from Config.Seed.
// Normal mode: [22s..58s]. Battery-saver (<20%): [55s..115s]. Zero fixed-interval heartbeats.
type KeepAliveScheduler struct {
	mu          sync.Mutex
	rng         *rand.Rand
	batterySave bool
}

// NewKeepAliveScheduler creates a deterministic keep-alive jitter generator.
// Seed source: Config.Seed -> rand.New(rand.NewSource(seed)).
func NewKeepAliveScheduler(seed int64, batterySaver bool) *KeepAliveScheduler {
	return &KeepAliveScheduler{
		rng:         rand.New(rand.NewSource(seed ^ 0x51a7f3c9)),
		batterySave: batterySaver,
	}
}

// NextInterval returns the next uniform jittered keep-alive duration.
func (k *KeepAliveScheduler) NextInterval() time.Duration {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.batterySave {
		return time.Duration(55000+k.rng.Intn(60001)) * time.Millisecond
	}
	return time.Duration(22000+k.rng.Intn(36001)) * time.Millisecond
}

// NoiseHandshakeState implements Noise_NK_25519_ChaChaPoly_SHA256 (<- s ... -> e, es <- e, ee).
type NoiseHandshakeState struct {
	ck        [32]byte
	h         [32]byte
	ePriv     *ecdh.PrivateKey
	remotePub *ecdh.PublicKey
}

func initNoiseNK(serverStaticPub []byte) (*NoiseHandshakeState, error) {
	pub, err := ecdh.X25519().NewPublicKey(serverStaticPub)
	if err != nil {
		return nil, fmt.Errorf("anchor: invalid server static pubkey: %w", err)
	}
	h0 := sha256.Sum256([]byte(noiseProtocolName))
	st := &NoiseHandshakeState{ck: h0, h: h0, remotePub: pub}
	st.mixHash([]byte("valtis-anchor-prologue-v1"))
	st.mixHash(pub.Bytes())
	return st, nil
}

func (n *NoiseHandshakeState) mixHash(data []byte) {
	h := sha256.New()
	h.Write(n.h[:])
	h.Write(data)
	copy(n.h[:], h.Sum(nil))
}

func (n *NoiseHandshakeState) mixKey(dhOut []byte) (cipher.AEAD, error) {
	r := hkdf.New(sha256.New, dhOut, n.ck[:], []byte("noise-nk-mixkey"))
	var nextCK, k [32]byte
	if _, err := io.ReadFull(r, nextCK[:]); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(r, k[:]); err != nil {
		return nil, err
	}
	n.ck = nextCK
	return chacha20poly1305.New(k[:])
}

// generateX25519Key reads 32 bytes directly from r for strict determinism under seeded PRNGs.
func generateX25519Key(r io.Reader) (*ecdh.PrivateKey, error) {
	var raw [32]byte
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return nil, err
	}
	return ecdh.X25519().NewPrivateKey(raw[:])
}

// BuildClientMsg1 performs Noise_NK initiator message 1 (-> e, es) with timestamp bucket & deterministic pad.
func BuildClientMsg1(rngReader io.Reader, seed int64, serverStaticPub []byte, unixSec int64, batterySaver bool) (*NoiseHandshakeState, []byte, error) {
	st, err := initNoiseNK(serverStaticPub)
	if err != nil {
		return nil, nil, err
	}
	ePriv, err := generateX25519Key(rngReader)
	if err != nil {
		return nil, nil, err
	}
	st.ePriv = ePriv
	ePub := ePriv.PublicKey().Bytes()
	st.mixHash(ePub)

	es, err := ePriv.ECDH(st.remotePub)
	if err != nil {
		return nil, nil, err
	}
	aead, err := st.mixKey(es)
	if err != nil {
		return nil, nil, err
	}

	// Payload: 8-byte timestamp bucket + deterministic padding (0 bytes if batterySaver).
	padLen := 0
	if !batterySaver {
		prng := rand.New(rand.NewSource(seed))
		padLen = 16 + prng.Intn(81)
	}
	plain := make([]byte, 8+padLen)
	binary.BigEndian.PutUint64(plain[:8], uint64(unixSec/30))
	if padLen > 0 {
		prng := rand.New(rand.NewSource(seed + 1))
		for i := 8; i < len(plain); i++ {
			plain[i] = byte(prng.Intn(256))
		}
	}

	var zeroNonce [12]byte
	ct := aead.Seal(nil, zeroNonce[:], plain, st.h[:])
	st.mixHash(ct)

	msg1 := make([]byte, 32+len(ct))
	copy(msg1[:32], ePub)
	copy(msg1[32:], ct)
	return st, msg1, nil
}

// RespondServerMsg2 validates Msg1 in constant time (returns error -> caller drops silently with 0 bytes)
// and emits Noise_NK responder Msg2 (<- e, ee) with an encrypted session ticket.
func RespondServerMsg2(rngReader io.Reader, serverStaticPriv *ecdh.PrivateKey, msg1 []byte, nowUnix int64, ticket [8]byte) (msg2 []byte, srvSess *TransportSession, err error) {
	if len(msg1) < 32+8+16 {
		return nil, nil, errors.New("anchor: short msg1")
	}
	st, err := initNoiseNK(serverStaticPriv.PublicKey().Bytes())
	if err != nil {
		return nil, nil, err
	}
	clientEPubBytes := msg1[:32]
	ct1 := msg1[32:]
	clientEPub, err := ecdh.X25519().NewPublicKey(clientEPubBytes)
	if err != nil {
		return nil, nil, errors.New("anchor: invalid client ephemeral key")
	}
	st.mixHash(clientEPubBytes)

	es, err := serverStaticPriv.ECDH(clientEPub)
	if err != nil {
		return nil, nil, err
	}
	aead1, err := st.mixKey(es)
	if err != nil {
		return nil, nil, err
	}
	var zeroNonce [12]byte
	plain1, err := aead1.Open(nil, zeroNonce[:], ct1, st.h[:])
	if err != nil || len(plain1) < 8 {
		return nil, nil, errors.New("anchor: msg1 authentication failed")
	}
	st.mixHash(ct1)

	bucket := int64(binary.BigEndian.Uint64(plain1[:8]))
	nowBucket := nowUnix / 30
	if bucket < nowBucket-1 || bucket > nowBucket+1 {
		return nil, nil, errors.New("anchor: msg1 timestamp out of window")
	}

	// Responder message 2: <- e, ee
	sEph, err := generateX25519Key(rngReader)
	if err != nil {
		return nil, nil, err
	}
	sEPubBytes := sEph.PublicKey().Bytes()
	st.mixHash(sEPubBytes)

	ee, err := sEph.ECDH(clientEPub)
	if err != nil {
		return nil, nil, err
	}
	aead2, err := st.mixKey(ee)
	if err != nil {
		return nil, nil, err
	}
	ct2 := aead2.Seal(nil, zeroNonce[:], ticket[:], st.h[:])
	st.mixHash(ct2)

	msg2 = make([]byte, 32+len(ct2))
	copy(msg2[:32], sEPubBytes)
	copy(msg2[32:], ct2)

	srvSess, err = splitNoiseTransport(st.ck[:], false, DefaultSeed, 0.06, false, ticket)
	if err != nil {
		return nil, nil, err
	}
	return msg2, srvSess, nil
}

// FinishClientHandshake completes Noise_NK on the client and splits transport + encrypted length keys.
func FinishClientHandshake(st *NoiseHandshakeState, msg2 []byte, seed int64, budget float64, batterySaver bool) (*TransportSession, error) {
	if len(msg2) < 32+8+16 {
		return nil, errors.New("anchor: short msg2")
	}
	sEPubBytes := msg2[:32]
	ct2 := msg2[32:]
	sEPub, err := ecdh.X25519().NewPublicKey(sEPubBytes)
	if err != nil {
		return nil, err
	}
	st.mixHash(sEPubBytes)

	ee, err := st.ePriv.ECDH(sEPub)
	if err != nil {
		return nil, err
	}
	aead2, err := st.mixKey(ee)
	if err != nil {
		return nil, err
	}
	var zeroNonce [12]byte
	ticketBytes, err := aead2.Open(nil, zeroNonce[:], ct2, st.h[:])
	if err != nil || len(ticketBytes) != 8 {
		return nil, errors.New("anchor: msg2 authentication failed")
	}
	st.mixHash(ct2)

	var ticket [8]byte
	copy(ticket[:], ticketBytes)
	return splitNoiseTransport(st.ck[:], true, seed, budget, batterySaver, ticket)
}

// TransportSession encrypts both frame lengths (k_len) and payloads (k_data) with zero plaintext metadata.
type TransportSession struct {
	mu           sync.Mutex
	txLenAEAD    cipher.AEAD
	txDataAEAD   cipher.AEAD
	rxLenAEAD    cipher.AEAD
	rxDataAEAD   cipher.AEAD
	txNonce      uint64
	rxNonce      uint64
	ticket       [8]byte
	rng          *rand.Rand
	budget       float64
	batterySaver bool
	payloadBytes int64
	paddingBytes int64
	ka           *KeepAliveScheduler
}

func splitNoiseTransport(ck []byte, isClient bool, seed int64, budget float64, batterySaver bool, ticket [8]byte) (*TransportSession, error) {
	r := hkdf.New(sha256.New, ck, nil, []byte("valtis-anchor-split-v1"))
	var kCLen, kCData, kSLen, kSData [32]byte
	for _, dst := range [][]byte{kCLen[:], kCData[:], kSLen[:], kSData[:]} {
		if _, err := io.ReadFull(r, dst); err != nil {
			return nil, err
		}
	}
	cLen, err := chacha20poly1305.New(kCLen[:])
	if err != nil {
		return nil, err
	}
	cData, err := chacha20poly1305.New(kCData[:])
	if err != nil {
		return nil, err
	}
	sLen, err := chacha20poly1305.New(kSLen[:])
	if err != nil {
		return nil, err
	}
	sData, err := chacha20poly1305.New(kSData[:])
	if err != nil {
		return nil, err
	}

	sess := &TransportSession{
		ticket:       ticket,
		rng:          rand.New(rand.NewSource(seed)),
		budget:       budget,
		batterySaver: batterySaver,
		ka:           NewKeepAliveScheduler(seed, batterySaver),
	}
	if isClient {
		sess.txLenAEAD, sess.txDataAEAD = cLen, cData
		sess.rxLenAEAD, sess.rxDataAEAD = sLen, sData
	} else {
		sess.txLenAEAD, sess.txDataAEAD = sLen, sData
		sess.rxLenAEAD, sess.rxDataAEAD = cLen, cData
	}
	return sess, nil
}

// SessionTicket returns the opaque 8-byte session ticket used for resumption and MOBIKE migration.
func (s *TransportSession) SessionTicket() [8]byte {
	return s.ticket
}

// NextKeepAlive returns the next uniform jittered keep-alive interval (zero fixed heartbeat).
func (s *TransportSession) NextKeepAlive() time.Duration {
	return s.ka.NextInterval()
}

// OverheadRatio reports cumulative padding / payload ratio (strictly 0.0 in battery-saver mode).
func (s *TransportSession) OverheadRatio() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.payloadBytes == 0 {
		return 0
	}
	return float64(s.paddingBytes) / float64(s.payloadBytes)
}

// SealFrame encrypts both the 2-byte length header and the padded frame body.
func (s *TransportSession) SealFrame(frameType byte, payload []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(payload) > 16300 {
		return nil, errors.New("anchor: payload exceeds 16300 bytes")
	}
	s.payloadBytes += int64(len(payload))

	padLen := 0
	if !s.batterySaver && s.budget > 0 {
		desired := 1 + s.rng.Intn(32)
		maxPad := int64(math.Floor(float64(s.payloadBytes) * s.budget))
		rem := maxPad - s.paddingBytes
		if rem > 0 {
			if int64(desired) > rem {
				desired = int(rem)
			}
			padLen = desired
			s.paddingBytes += int64(padLen)
		}
	}

	body := make([]byte, 1+2+len(payload)+padLen)
	body[0] = frameType
	binary.BigEndian.PutUint16(body[1:3], uint16(len(payload)))
	copy(body[3:3+len(payload)], payload)
	for i := 3 + len(payload); i < len(body); i++ {
		body[i] = byte(s.rng.Intn(256))
	}

	s.txNonce++
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], s.txNonce)

	ctBody := s.txDataAEAD.Seal(nil, nonce[:], body, nil)

	var lenPlain [2]byte
	binary.BigEndian.PutUint16(lenPlain[:], uint16(len(ctBody)))
	ctLen := s.txLenAEAD.Seal(nil, nonce[:], lenPlain[:], nil)

	wire := make([]byte, len(ctLen)+len(ctBody))
	copy(wire[:len(ctLen)], ctLen)
	copy(wire[len(ctLen):], ctBody)
	return wire, nil
}

// OpenFrame decrypts the encrypted length prefix, authenticates the body, and strips padding.
func (s *TransportSession) OpenFrame(wire []byte) (byte, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(wire) < 18+16 {
		return 0, nil, errors.New("anchor: short frame")
	}
	s.rxNonce++
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], s.rxNonce)

	lenPlain, err := s.rxLenAEAD.Open(nil, nonce[:], wire[:18], nil)
	if err != nil {
		return 0, nil, fmt.Errorf("anchor: header auth failed: %w", err)
	}
	bodyLen := int(binary.BigEndian.Uint16(lenPlain))
	if 18+bodyLen != len(wire) {
		return 0, nil, errors.New("anchor: encrypted length mismatch")
	}

	plain, err := s.rxDataAEAD.Open(nil, nonce[:], wire[18:], nil)
	if err != nil || len(plain) < 3 {
		return 0, nil, errors.New("anchor: body auth failed")
	}
	ft := plain[0]
	plen := int(binary.BigEndian.Uint16(plain[1:3]))
	if 3+plen > len(plain) {
		return 0, nil, errors.New("anchor: inner payload length invalid")
	}
	out := make([]byte, plen)
	copy(out, plain[3:3+plen])
	return ft, out, nil
}

// BuildMigrateRequest creates an authenticated MOBIKE-like migration frame carrying ticket + nonce.
func (s *TransportSession) BuildMigrateRequest(challenge uint64) ([]byte, error) {
	var body [16]byte
	copy(body[:8], s.ticket[:])
	binary.BigEndian.PutUint64(body[8:], challenge)
	return s.SealFrame(FrameMigrateReq, body[:])
}

// VerifyMigrateRequest validates a received MOBIKE migration frame against the active session ticket.
func (s *TransportSession) VerifyMigrateRequest(wire []byte) (uint64, error) {
	ft, payload, err := s.OpenFrame(wire)
	if err != nil {
		return 0, err
	}
	if ft != FrameMigrateReq || len(payload) != 16 {
		return 0, errors.New("anchor: invalid migrate request frame")
	}
	var got [8]byte
	copy(got[:], payload[:8])
	if got != s.ticket {
		return 0, errors.New("anchor: session ticket mismatch")
	}
	return binary.BigEndian.Uint64(payload[8:]), nil
}
