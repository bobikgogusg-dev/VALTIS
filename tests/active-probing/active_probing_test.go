package activeprobing

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"valtis-next/backend/protocols/aegis"
)

func TestActiveProbingAegisCamouflageAndUnauthorizedRejection(t *testing.T) {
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

	// 2. VALTIS-Aegis server with transparent SNI donor camouflage
	aegisLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer aegisLn.Close()
	psk := []byte("0123456789abcdef0123456789abcdef")
	go func() {
		for {
			c, err := aegisLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = aegis.HandleProbingConnection(conn, psk, "www.microsoft.com", donorLn.Addr().String(), time.Now().UTC().Unix(), func(c net.Conn, _ []byte) error {
					_, _ = c.Write([]byte("AEGIS-AUTH-OK"))
					return nil
				})
			}(c)
		}
	}()

	// Unauthenticated active probe must receive exact SNI donor response (zero VPN fingerprint)
	probe, err := net.DialTimeout("tcp", aegisLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = probe.Write([]byte("GET / HTTP/1.1\r\nHost: www.microsoft.com\r\n\r\n"))
	body, _ := io.ReadAll(probe)
	_ = probe.Close()
	if !strings.Contains(string(body), "Microsoft-IIS/10.0") || strings.Contains(string(body), "AEGIS-AUTH-OK") {
		t.Fatalf("VALTIS-Aegis active probe failed camouflage check: %q", string(body))
	}

	// 3. Closed-port mode (empty donor): unauthorized probe receives 0 bytes
	silentLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silentLn.Close()
	go func() {
		for {
			c, err := silentLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = aegis.HandleProbingConnection(conn, psk, "www.microsoft.com", "", time.Now().UTC().Unix(), nil)
			}(c)
		}
	}()

	sProbe, err := net.DialTimeout("tcp", silentLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = sProbe.Write([]byte("random-active-probe-payload-without-key"))
	sBody, _ := io.ReadAll(sProbe)
	_ = sProbe.Close()
	if len(sBody) != 0 {
		t.Fatalf("VALTIS-Aegis silent active probe leaked %d bytes (expected 0)", len(sBody))
	}
}
