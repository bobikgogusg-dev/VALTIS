package pool

import (
	"errors"
	"testing"

	"valtis-next/backend/protocols/aegis"
)

func TestPoolHealthCheckSelectionFailoverAndAegisIntegration(t *testing.T) {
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

	best, err := p.SelectBest()
	if err != nil || best.ID != "pl-1" || !best.BestNow {
		t.Fatalf("expected pl-1 as BestNow, got %+v err=%v", best, err)
	}

	next, err := p.Failover("pl-1", "resume-ticket-abc")
	if err != nil || next.ID != "de-1" || next.SessionTicket != "resume-ticket-abc" {
		t.Fatalf("expected failover to de-1 with ticket, got %+v err=%v", next, err)
	}

	if _, err := p.Failover("de-1", ""); !errors.Is(err, ErrNoHealthyServer) {
		t.Fatalf("expected ErrNoHealthyServer, got %v", err)
	}

	// VALTIS-Aegis integration: re-enable nodes, trigger TSPU 16KB wave -> Aegis gearbox fails over pool node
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

	acfg := aegis.DefaultConfig()
	acfg.Server = "198.51.100.1"
	acfg.ActiveGear = aegis.GearVisionReality
	acfg.Seed = 42
	gb, err := aegis.NewGearbox(acfg)
	if err != nil {
		t.Fatal(err)
	}
	gb.Start(true)
	waveSample := aegis.TelemetrySample{NetworkType: "wifi", StalledBytes: 16384}
	var switchedNode Node
	var switched bool
	for i := 0; i < 4; i++ {
		n, dec, err := p.SelectForAegis(gb, "pl-1", waveSample)
		if err != nil {
			t.Fatalf("SelectForAegis step %d failed: %v", i, err)
		}
		if dec.Switched {
			switched = true
			switchedNode = n
			break
		}
	}
	if !switched || switchedNode.ID != "de-1" || switchedNode.SessionTicket == "" {
		t.Fatalf("expected Aegis to failover from pl-1 to de-1 with resumption ticket, switched=%v node=%+v", switched, switchedNode)
	}
	if len(p.Nodes()) != 3 {
		t.Fatal("expected 3 sorted nodes from Nodes()")
	}
}
