package pool

import (
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/autoswitch"
	"valtis-next/backend/ping"
	"valtis-next/backend/protocols/aegis"
)

// ErrNoHealthyServer is returned when every server in the pool is currently unreachable.
var ErrNoHealthyServer = errors.New("pool: no healthy servers available")

// Node represents a single server in a provider/user pool with live health metrics.
type Node struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	URI              string  `json:"uri"`
	Address          string  `json:"address"`
	Region           string  `json:"region,omitempty"`
	Weight           int     `json:"weight,omitempty"`
	LatencyMs        float64 `json:"latencyMs"`
	SuccessRate      float64 `json:"successRate"` // [0.0..1.0]
	Healthy          bool    `json:"healthy"`
	BestNow          bool    `json:"bestNow"`
	ConsecutiveFails int     `json:"consecutiveFails"`
	ProbesTotal      int     `json:"probesTotal"`
	ProbesOK         int     `json:"probesOk"`
	LastCheckedUnix  int64   `json:"lastCheckedUnix,omitempty"`
	SessionTicket    string  `json:"sessionTicket,omitempty"`
}

// ProbeFunc measures a node's RTT via ping + real protocol probe.
type ProbeFunc func(node Node) (latencyMs float64, ok bool)

// Pool manages server health checks, lowest-latency + highest-success-rate selection,
// session-resumption failover, and VALTIS-Aegis gearbox integration.
type Pool struct {
	mu      sync.RWMutex
	nodes   []Node
	active  string
	probeFn ProbeFunc
}

// New creates a new Pool backed by the supplied ping engine (or custom ProbeFunc).
func New(pingEng *ping.Engine) *Pool {
	p := &Pool{nodes: []Node{}}
	p.probeFn = func(n Node) (float64, bool) {
		if pingEng == nil {
			return 0, false
		}
		// Prefer real protocol probe for VALTIS schemes, TCP handshake otherwise
		probeType := ping.TypeTCP
		target := n.Address
		uriLow := strings.ToLower(strings.TrimSpace(n.URI))
		if strings.HasPrefix(uriLow, "valtis-") || strings.HasPrefix(uriLow, "aegis://") {
			probeType = ping.TypeProtocol
			target = n.URI
		}
		s, err := pingEng.Probe(probeType, target, "")
		if err != nil || !s.OK {
			return 0, false
		}
		return s.LatencyMs, true
	}
	return p
}

// SetProbeFunc overrides health probing (used in tests and custom telemetry probes).
func (p *Pool) SetProbeFunc(fn ProbeFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.probeFn = fn
}

// SetNodes replaces the pool inventory while preserving prior health history by ID.
func (p *Pool) SetNodes(nodes []Node) {
	p.mu.Lock()
	defer p.mu.Unlock()
	prev := make(map[string]Node, len(p.nodes))
	for _, n := range p.nodes {
		prev[n.ID] = n
	}
	next := make([]Node, 0, len(nodes))
	for _, n := range nodes {
		if old, ok := prev[n.ID]; ok {
			n.LatencyMs = old.LatencyMs
			n.SuccessRate = old.SuccessRate
			n.Healthy = old.Healthy
			n.ProbesTotal = old.ProbesTotal
			n.ProbesOK = old.ProbesOK
			n.SessionTicket = old.SessionTicket
		} else if n.SuccessRate == 0 && n.ProbesTotal == 0 {
			n.SuccessRate = 1.0
			n.Healthy = true
		}
		next = append(next, n)
	}
	p.nodes = next
	p.markBestLocked()
}

// HealthCheckAll probes every node in the pool, updates latency + success rate, and recomputes BestNow.
func (p *Pool) HealthCheckAll() []Node {
	p.mu.RLock()
	snapshot := append([]Node(nil), p.nodes...)
	probe := p.probeFn
	p.mu.RUnlock()

	type res struct {
		id string
		ms float64
		ok bool
	}
	results := make([]res, len(snapshot))
	var wg sync.WaitGroup
	for i, n := range snapshot {
		wg.Add(1)
		go func(idx int, node Node) {
			defer wg.Done()
			ms, ok := probe(node)
			results[idx] = res{id: node.ID, ms: ms, ok: ok}
		}(i, n)
	}
	wg.Wait()

	now := time.Now().Unix()
	p.mu.Lock()
	defer p.mu.Unlock()
	byID := make(map[string]int, len(p.nodes))
	for i, n := range p.nodes {
		byID[n.ID] = i
	}
	for _, r := range results {
		idx, ok := byID[r.id]
		if !ok {
			continue
		}
		n := &p.nodes[idx]
		n.ProbesTotal++
		n.LastCheckedUnix = now
		if r.ok {
			n.ProbesOK++
			n.LatencyMs = math.Round(r.ms*100) / 100
			n.ConsecutiveFails = 0
			n.Healthy = true
		} else {
			n.ConsecutiveFails++
			n.Healthy = false
		}
		n.SuccessRate = math.Round((float64(n.ProbesOK)/float64(n.ProbesTotal))*1000) / 1000
	}
	p.markBestLocked()
	return append([]Node(nil), p.nodes...)
}

// SelectBest picks the healthy node with the lowest composite score (latency / max(successRate, 0.1)).
func (p *Pool) SelectBest() (Node, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	idx := p.bestIndexLocked("")
	if idx < 0 {
		return Node{}, ErrNoHealthyServer
	}
	p.active = p.nodes[idx].ID
	p.markBestLocked()
	return p.nodes[idx], nil
}

// Failover marks failedID unhealthy and seamlessly selects the next best healthy server while
// carrying over the session resumption ticket so the connection recovers without full session loss.
func (p *Pool) Failover(failedID, sessionTicket string) (Node, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.nodes {
		if p.nodes[i].ID == failedID {
			p.nodes[i].Healthy = false
			p.nodes[i].ConsecutiveFails++
			p.nodes[i].BestNow = false
		}
	}
	idx := p.bestIndexLocked(failedID)
	if idx < 0 {
		return Node{}, ErrNoHealthyServer
	}
	if sessionTicket != "" {
		p.nodes[idx].SessionTicket = sessionTicket
	}
	p.active = p.nodes[idx].ID
	p.markBestLocked()
	return p.nodes[idx], nil
}

// SelectForAegis integrates Pool health selection with the VALTIS-Aegis adaptive gearbox:
// when Aegis enters StateShifting after detecting a TSPU/GFW wave, it fails over to the next healthy pool server.
func (p *Pool) SelectForAegis(gb *aegis.Gearbox, currentID string, sample aegis.TelemetrySample) (Node, aegis.ShiftDecision, error) {
	if gb == nil {
		n, err := p.SelectBest()
		return n, aegis.ShiftDecision{}, err
	}
	if gb.State() == aegis.StateShifting {
		dec := gb.CommitShift(true, sample.NetworkType)
		if dec.Switched {
			n, err := p.Failover(currentID, "aegis-resume-"+string(dec.ToGear))
			return n, dec, err
		}
		n, err := p.SelectBest()
		return n, dec, err
	}
	dec := gb.Observe(sample)
	p.mu.RLock()
	for _, n := range p.nodes {
		if n.ID == currentID && n.Healthy {
			p.mu.RUnlock()
			return n, dec, nil
		}
	}
	p.mu.RUnlock()
	n, err := p.SelectBest()
	return n, dec, err
}

// Nodes returns a copy of all pool nodes sorted with the BestNow node indicated.
func (p *Pool) Nodes() []Node {
	p.mu.RLock()
	defer p.mu.RUnlock()
	cp := append([]Node(nil), p.nodes...)
	sort.SliceStable(cp, func(i, j int) bool {
		if cp[i].BestNow != cp[j].BestNow {
			return cp[i].BestNow
		}
		return scoreNode(cp[i]) < scoreNode(cp[j])
	})
	return cp
}

func (p *Pool) markBestLocked() {
	bestIdx := p.bestIndexLocked("")
	for i := range p.nodes {
		p.nodes[i].BestNow = (i == bestIdx)
	}
}

func (p *Pool) bestIndexLocked(excludeID string) int {
	bestIdx := -1
	bestScore := math.MaxFloat64
	for i, n := range p.nodes {
		if !n.Healthy || (excludeID != "" && n.ID == excludeID) || autoswitch.IsLTELocationName(n.Name) {
			continue
		}
		sc := scoreNode(n)
		if sc < bestScore {
			bestScore = sc
			bestIdx = i
		}
	}
	return bestIdx
}

func scoreNode(n Node) float64 {
	if !n.Healthy {
		return math.MaxFloat64 / 2
	}
	sr := n.SuccessRate
	if sr < 0.1 {
		sr = 0.1
	}
	lat := n.LatencyMs
	if lat <= 0 {
		lat = 50.0
	}
	return lat / sr
}
