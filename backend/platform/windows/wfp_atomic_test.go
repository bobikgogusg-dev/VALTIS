//go:build windows

package winplatform

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestWFPAtomicReplacementZeroUnprotectedGapAndRollback(t *testing.T) {
	var ops []string
	var nextID uint64 = 100
	failOnAdd := 0
	failDelete := false
	addCount := 0

	w := &WFPFirewallBackend{
		luidRetries: 0,
		api: wfpAPI{
			isElevated: func() bool { return true },
			engineOpen: func(session *fwpmSession0) (uintptr, uint32) {
				ops = append(ops, "open")
				return 0xCAFE, 0
			},
			engineClose: func(handle uintptr) {
				ops = append(ops, "close")
			},
			subLayerAdd: func(handle uintptr, sl *fwpmSubLayer0) uint32 {
				ops = append(ops, "sublayer_add")
				return 0
			},
			subLayerDelete: func(handle uintptr, key *windows.GUID) {
				ops = append(ops, "sublayer_del")
			},
			filterAdd: func(handle uintptr, flt *fwpmFilter0) (uint64, uint32) {
				addCount++
				if failOnAdd > 0 && addCount == failOnAdd {
					ops = append(ops, "add_fail")
					return 0, 0x80320001
				}
				nextID++
				ops = append(ops, "add")
				return nextID, 0
			},
			filterDelete: func(handle uintptr, id uint64) {
				ops = append(ops, "del")
			},
			filterDeleteRC: func(handle uintptr, id uint64) uint32 {
				if failDelete {
					ops = append(ops, "del_fail")
					return 0x80320002
				}
				ops = append(ops, "del")
				return 0
			},
			txnBegin: func(handle uintptr) uint32 {
				ops = append(ops, "txn_begin")
				return 0
			},
			txnCommit: func(handle uintptr) uint32 {
				ops = append(ops, "txn_commit")
				return 0
			},
			txnAbort: func(handle uintptr) uint32 {
				ops = append(ops, "txn_abort")
				return 0
			},
			lookupLUID: func(ifaceName string) (uint64, bool) {
				if ifaceName == "missing-tun" {
					return 0, false
				}
				return 42, true
			},
		},
	}

	// 1. Initial install with 2 comma-separated endpoints (multi-outbound JSON!)
	if err := w.InstallKillSwitch("198.51.100.1,203.0.113.2", "valtis-tun0"); err != nil {
		t.Fatalf("initial InstallKillSwitch failed: %v", err)
	}
	initialCount := w.ActiveFilterCount()
	if initialCount != 10 { // 4 loopback + 2 v4 endpoints + 2 tun + 2 block
		t.Fatalf("expected 10 filters for 2 endpoints, got %d", initialCount)
	}

	// 2. Replacement MUST run inside one WFP transaction (txn_begin -> adds -> dels -> txn_commit)!
	ops = nil
	if err := w.InstallKillSwitch("198.51.100.9", "valtis-tun0"); err != nil {
		t.Fatalf("replacement InstallKillSwitch failed: %v", err)
	}
	if len(ops) < 3 || ops[0] != "txn_begin" || ops[len(ops)-1] != "txn_commit" {
		t.Fatalf("expected transactional WFP swap [txn_begin ... txn_commit], got ops=%v", ops)
	}
	sawDel := false
	for _, op := range ops {
		if op == "close" {
			t.Fatalf("atomic replacement MUST NOT close active WFP session mid-switch! ops=%v", ops)
		}
		if op == "del" {
			sawDel = true
		}
		if op == "add" && sawDel {
			t.Fatalf("old filters were deleted BEFORE new filters finished staging! ops=%v", ops)
		}
	}
	if w.ActiveFilterCount() != 9 {
		t.Fatalf("expected 9 filters after replacement, got %d", w.ActiveFilterCount())
	}

	// 3. Failed TUN lookup during replacement MUST leave all 9 existing filters untouched!
	if err := w.InstallKillSwitch("198.51.100.5", "missing-tun"); err == nil {
		t.Fatal("expected missing TUN lookup to fail")
	}
	if w.ActiveFilterCount() != 9 {
		t.Fatalf("failed TUN lookup MUST preserve existing 9 filters, got %d", w.ActiveFilterCount())
	}

	// 4. Failed filterAdd mid-replacement MUST abort transaction and preserve existing 9!
	ops = nil
	addCount = 0
	failOnAdd = 3
	if err := w.InstallKillSwitch("198.51.100.6", "valtis-tun0"); err == nil {
		t.Fatal("expected mid-replacement filterAdd failure")
	}
	if w.ActiveFilterCount() != 9 {
		t.Fatalf("mid-replacement failure MUST preserve existing 9 filters fail-closed, got %d", w.ActiveFilterCount())
	}

	// 5. Failed filterDeleteRC MUST abort transaction and NEVER leave stale permits!
	failOnAdd = 0
	failDelete = true
	if err := w.InstallKillSwitch("198.51.100.7", "valtis-tun0"); err == nil {
		t.Fatal("expected filterDeleteRC failure to abort transaction")
	}
	if w.ActiveFilterCount() != 9 {
		t.Fatalf("failed delete MUST abort transaction and preserve existing 9 filters, got %d", w.ActiveFilterCount())
	}
}
