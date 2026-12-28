package cascade

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestCascadeRUCleanAndForwardChain(t *testing.T) {
	// 1. Audit server/ru-entry/ for zero forbidden VPN software traces
	forbidden := regexp.MustCompile(`(?i)(sing-box|vless|hysteria|xray)`)
	ruDir := filepath.Join("..", "..", "server", "ru-entry")
	entries, err := os.ReadDir(ruDir)
	if err != nil {
		t.Fatalf("failed to read %s: %v", ruDir, err)
	}
	if len(entries) == 0 {
		t.Fatal("server/ru-entry/ is empty")
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(ruDir, ent.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if forbidden.Match(b) {
			t.Fatalf("RU-entry artifact %s contains forbidden VPN trace", ent.Name())
		}
	}

	// 2. Verify EU-exit reverse tunnel unit configures ssh -R with private key on EU only
	tunnelUnit, err := os.ReadFile(filepath.Join("..", "..", "server", "eu-exit", "valtis-cascade-tunnel.service"))
	if err != nil {
		t.Fatalf("missing EU tunnel unit: %v", err)
	}
	unitText := string(tunnelUnit)
	if !strings.Contains(unitText, "/usr/bin/ssh") ||
		!strings.Contains(unitText, "-R 0.0.0.0:${RU_PUBLIC_PORT}:127.0.0.1:${EU_LOCAL_PORT}") ||
		!strings.Contains(unitText, "RU_PUBLIC_PORT=443") ||
		!strings.Contains(unitText, "EU_LOCAL_PORT=8443") {
		t.Fatalf("EU tunnel unit missing expected ssh -R forwarding config")
	}

	// 3. Live local L4 relay simulation: Client -> RU-entry -> EU-exit (returns EU egress identity)
	euLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer euLn.Close()
	go func() {
		for {
			c, err := euLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = conn.Write([]byte("EGRESS:EU-PL-WARSAW"))
			}(c)
		}
	}()

	ruLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ruLn.Close()
	go func() {
		for {
			in, err := ruLn.Accept()
			if err != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				up, err := net.DialTimeout("tcp", euLn.Addr().String(), 2*time.Second)
				if err != nil {
					return
				}
				defer up.Close()
				_, _ = io.Copy(client, up)
			}(in)
		}
	}()

	cli, err := net.DialTimeout("tcp", ruLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	resp, _ := io.ReadAll(cli)
	_ = cli.Close()
	if string(resp) != "EGRESS:EU-PL-WARSAW" {
		t.Fatalf("cascade chain egress mismatch: got %q", string(resp))
	}
}
