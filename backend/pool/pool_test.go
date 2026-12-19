package pool

import (
	"errors"
	"testing"

	"valtis-next/backend/protocols/apex"
)

func TestPoolHealthCheckSelectionFailoverAndAPEXIntegration(t *testing.T) {
	p := New(nil)
	p.SetNodes([]Node{
		{ID: "pl-1", Name: "Warsaw #1", Address: "198.51.100.1:443", Region: "PL"},
		{ID: "de-1", Name: "Frankfurt #1", Address: "198.51.100.2:443", Region: "DE"},
		{ID: "fr-1", Name: "Paris #1", Address: "198.51.100.3:443", Region: "FR"},
	})

	p.SetProbeFunc(func(n Node) (float64, bool) {
		switch n.ID {
		case "pl-1":
			return 32.0, true
		case "de-1":
			return 58.0, true
		default:
			return 0, false
		}
	})

	nodes := p.HealthCheckAll()
	if len(nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(nodes))
	}

	// Warsaw (32ms, 100% success) must be selected as BestNow
	best, err := p.SelectBest()
	if err != nil || best.ID != "pl-1" || !best.BestNow {
		t.Fatalf("expected pl-1 as BestNow, got %+v err=%v", best, err)
	}

	// Failover from pl-1 -> seamlessly moves to de-1 with session resumption ticket
	next, err := p.Failover("pl-1", "resume-ticket-abc")
	if err != nil || next.ID != "de-1" || next.SessionTicket != "resume-ticket-abc" {
		t.Fatalf("expected failover to de-1 with ticket, got %+v err=%v", next, err)
	}

	// Failover when no healthy nodes remain -> ErrNoHealthyServer
	if _, err := p.Failover("de-1", ""); !errors.Is(err, ErrNoHealthyServer) {
		t.Fatalf("expected ErrNoHealthyServer, got %v", err)
	}

	// APEX integration: re-enable nodes, trigger K_fail >= 3 + dwell -> APEX auto-selects healthy pool node
	p.SetProbeFunc(func(n Node) (float64, bool) {
		if n.ID == "de-1" {
			return 40.0, true
		}
		if n.ID == "pl-1" {
			return 25.0, true
		}
		return 0, false
	})
	p.HealthCheckAll()

	ctrl, err := apex.NewController(apex.Config{Mode: "native", Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	ctrl.Start(true)
	badSample := apex.DPIProfileSample{HandshakeFailed: true, TCPRstObserved: true, LossRatio: 0.90}
	var switchedNode Node
	var switched bool
	for i := 0; i < 6; i++ {
		n, dec, err := p.SelectForAPEX(ctrl, "pl-1", badSample)
		if err != nil {
			t.Fatalf("SelectForAPEX step %d failed: %v", i, err)
		}
		if dec.Switched {
			switched = true
			switchedNode = n
			break
		}
	}
	if !switched || switchedNode.ID != "de-1" || switchedNode.SessionTicket == "" {
		t.Fatalf("expected APEX to failover from pl-1 to de-1 with resumption ticket, switched=%v node=%+v", switched, switchedNode)
	}
	if len(p.Nodes()) != 3 {
		t.Fatal("expected 3 sorted nodes from Nodes()")
	}
}
