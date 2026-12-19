package activeprobing

import (
	"crypto/ecdh"
	"io"
	"math/rand"
	"net"
	"strings"
	"testing"
	"time"

	"valtis-next/backend/protocols/anchor"
	"valtis-next/backend/protocols/ghost"
)

func TestActiveProbingGhostCamouflageAndAnchorClosedPort(t *testing.T) {
	// 1. Mock SNI donor returning realistic HTTPS/HTTP response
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
				_, _ = conn.Write([]byte("HTTP/1.1 301 Moved Permanently\r\nServer: Microsoft-IIS/10.0\r\nLocation: https://www.microsoft.com/\r\n\r\n"))
			}(c)
		}
	}()

	// 2. GHOST server with Camouflage Mode
	ghostLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ghostLn.Close()
	psk := []byte("0123456789abcdef0123456789abcdef")
	go func() {
		for {
			c, err := ghostLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = ghost.HandleCamouflageConnection(conn, psk, "www.microsoft.com", donorLn.Addr().String(), time.Now().UTC().Unix(), func(c net.Conn, pub []byte) error {
					_, _ = c.Write([]byte("VPN-AUTH-OK"))
					return nil
				})
			}(c)
		}
	}()

	// Unauthenticated probe to GHOST must look identical to SNI donor
	probe, err := net.DialTimeout("tcp", ghostLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = probe.Write([]byte("GET / HTTP/1.1\r\nHost: www.microsoft.com\r\n\r\n"))
	body, _ := io.ReadAll(probe)
	_ = probe.Close()
	if !strings.Contains(string(body), "Microsoft-IIS/10.0") || strings.Contains(string(body), "VPN-AUTH-OK") {
		t.Fatalf("GHOST active probe failed camouflage check: %q", string(body))
	}

	// 3. ANCHOR server with closed-port active probing defense
	rng := rand.New(rand.NewSource(42))
	var kb [32]byte
	for i := range kb {
		kb[i] = byte(rng.Intn(256))
	}
	srvPriv, _ := ecdh.X25519().NewPrivateKey(kb[:])
	anchorLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer anchorLn.Close()
	go func() {
		for {
			c, err := anchorLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = anchor.HandleClosedPortConnection(conn, srvPriv, time.Now().UTC().Unix(), [8]byte{1, 2, 3, 4, 5, 6, 7, 8}, nil)
			}(c)
		}
	}()

	aProbe, err := net.DialTimeout("tcp", anchorLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = aProbe.Write([]byte("random-active-probe-payload-without-noise-key"))
	aBody, _ := io.ReadAll(aProbe)
	_ = aProbe.Close()
	if len(aBody) != 0 {
		t.Fatalf("ANCHOR active probe leaked %d bytes (expected 0 closed-port behavior)", len(aBody))
	}
}
