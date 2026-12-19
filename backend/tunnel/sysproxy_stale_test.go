package tunnel

import (
	"fmt"
	"net"
	"testing"
)

func getClosedLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen failed: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestClearStaleLocalhostProxy(t *testing.T) {
	deadAddr := getClosedLoopbackAddr(t)

	// 1. Dead single loopback proxy -> MUST be cleared
	store1 := &memProxyStore{
		snap: ProxySnapshot{Enable: 1, Server: deadAddr, Override: "<local>"},
	}
	mgr1 := NewSystemProxyManager(store1)
	cleared, err := mgr1.ClearStaleLocalhostProxy()
	if err != nil {
		t.Fatalf("ClearStaleLocalhostProxy dead failed: %v", err)
	}
	if cleared != deadAddr {
		t.Fatalf("expected cleared=%q, got %q", deadAddr, cleared)
	}
	if store1.snap.Enable != 0 || store1.snap.Server != "" || store1.snap.Override != "<local>" {
		t.Fatalf("unexpected proxy snapshot after dead clear: %+v", store1.snap)
	}

	// 2. Dead multi-scheme loopback proxy (http=...;https=...) -> MUST be cleared
	multiDead := fmt.Sprintf("http=%s;https=%s", deadAddr, deadAddr)
	store2 := &memProxyStore{
		snap: ProxySnapshot{Enable: 1, Server: multiDead, Override: "localhost"},
	}
	mgr2 := NewSystemProxyManager(store2)
	if cleared2, err := mgr2.ClearStaleLocalhostProxy(); err != nil || cleared2 != multiDead {
		t.Fatalf("expected multi-scheme dead proxy cleared, got cleared=%q err=%v", cleared2, err)
	}
	if store2.snap.Enable != 0 || store2.snap.Server != "" {
		t.Fatalf("expected multi-scheme dead proxy disabled, got %+v", store2.snap)
	}

	// 3. Alive loopback proxy -> MUST NOT be modified
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen alive failed: %v", err)
	}
	defer ln.Close()
	aliveAddr := ln.Addr().String()
	store3 := &memProxyStore{
		snap: ProxySnapshot{Enable: 1, Server: aliveAddr, Override: "<local>"},
	}
	mgr3 := NewSystemProxyManager(store3)
	if cleared3, err := mgr3.ClearStaleLocalhostProxy(); err != nil || cleared3 != "" {
		t.Fatalf("alive loopback proxy must not be cleared: cleared=%q err=%v", cleared3, err)
	}
	if store3.snap.Enable != 1 || store3.snap.Server != aliveAddr || store3.writeCalls != 0 {
		t.Fatalf("alive proxy was mutated: snap=%+v writes=%d", store3.snap, store3.writeCalls)
	}

	// 4. Non-loopback corporate proxy -> MUST NOT be modified
	store4 := &memProxyStore{
		snap: ProxySnapshot{Enable: 1, Server: "10.0.0.5:8080", Override: "<local>"},
	}
	mgr4 := NewSystemProxyManager(store4)
	if cleared4, err := mgr4.ClearStaleLocalhostProxy(); err != nil || cleared4 != "" {
		t.Fatalf("corporate proxy must not be cleared: cleared=%q err=%v", cleared4, err)
	}
	if store4.snap.Enable != 1 || store4.snap.Server != "10.0.0.5:8080" || store4.writeCalls != 0 {
		t.Fatalf("corporate proxy was mutated: snap=%+v writes=%d", store4.snap, store4.writeCalls)
	}

	// 5. Engine.ApplyPostStart in TUN mode automatically clears stale dead localhost proxy
	store5 := &memProxyStore{
		snap: ProxySnapshot{Enable: 1, Server: deadAddr, Override: "<local>"},
	}
	eng := NewEngine(t.TempDir(), store5)
	eng.SetDetectors(func() []string { return nil }, func(string, int) error { return nil })
	cfg := DefaultConfig()
	cfg.Mode = ModeTUN
	if _, err := eng.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig TUN: %v", err)
	}
	eff, _, err := eng.Prepare("", false)
	if err != nil {
		t.Fatalf("Prepare TUN: %v", err)
	}
	if err := eng.ApplyPostStart(eff, false); err != nil {
		t.Fatalf("ApplyPostStart TUN: %v", err)
	}
	if store5.snap.Enable != 0 || store5.snap.Server != "" {
		t.Fatalf("TUN ApplyPostStart failed to clear stale dead localhost proxy: %+v", store5.snap)
	}
}
