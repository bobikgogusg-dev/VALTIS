package tunnel

import (
	"sync"
	"testing"
)

type recordingProxyStore struct {
	mu     sync.Mutex
	cur    ProxySnapshot
	writes []ProxySnapshot
}

func (r *recordingProxyStore) Read() (ProxySnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cur, nil
}

func (r *recordingProxyStore) Write(snap ProxySnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cur = snap
	r.writes = append(r.writes, snap)
	return nil
}

func TestV151_RestoreDoesNotClobberThirdPartyProxy(t *testing.T) {
	store := &recordingProxyStore{cur: ProxySnapshot{Enable: 0}}
	mgr := NewSystemProxyManager(store)

	if err := mgr.Apply("127.0.0.1:20809"); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	// Simulate another VPN client (e.g. Happ) taking over WinINET proxy mid-session
	_ = store.Write(ProxySnapshot{Enable: 1, Server: "127.0.0.1:10809"})

	if err := mgr.Restore(); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cur, _ := store.Read()
	if cur.Enable != 1 || cur.Server != "127.0.0.1:10809" {
		t.Fatalf("Restore clobbered third-party proxy: got %+v", cur)
	}
}

func TestV151_ProxyGuardGenerationInvalidatedOnStop(t *testing.T) {
	store := &recordingProxyStore{cur: ProxySnapshot{Enable: 0}}
	eng := NewEngine("", store)
	cfg := DefaultConfig()
	cfg.Mode = ModeSystemProxy
	cfg.HTTPPort = 20809

	if err := eng.ApplyPostStart(cfg, false); err != nil {
		t.Fatalf("ApplyPostStart failed: %v", err)
	}
	genBefore := eng.guardGen
	if err := eng.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if eng.guardGen == genBefore {
		t.Fatal("expected guardGen to advance on Stop() so any in-flight guard tick aborts")
	}
	cur, _ := store.Read()
	if cur.Enable != 0 || cur.Server != "" {
		t.Fatalf("expected original proxy restored after Stop, got %+v", cur)
	}
}
