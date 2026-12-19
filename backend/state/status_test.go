package state

import "testing"

func TestStateServiceLifecycle(t *testing.T) {
	svc := NewStateService()

	st, err := svc.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if st.State != StateIdle {
		t.Fatalf("expected IDLE, got %s", st.State)
	}

	steps := []struct {
		ev   Event
		msg  string
		want ConnectionState
	}{
		{EventConnectRequested, "", StateConnecting},
		{EventConnectSucceeded, "", StateConnected},
		{EventLinkDegraded, "high packet loss", StateDegraded},
		{EventReconnectStarted, "fallback to anchor", StateReconnecting},
		{EventConnectSucceeded, "", StateConnected},
		{EventDisconnect, "", StateIdle},
		{EventConnectRequested, "", StateConnecting},
		{EventConnectTimeout, "handshake timeout", StateIdle},
	}

	for _, tc := range steps {
		got, err := svc.Transition(tc.ev, tc.msg)
		if err != nil {
			t.Fatalf("Transition(%s) failed: %v", tc.ev, err)
		}
		if got.State != tc.want {
			t.Fatalf("after %s: got %s, want %s", tc.ev, got.State, tc.want)
		}
	}
}

func TestStateServiceEdgeTransitions(t *testing.T) {
	svc := NewStateService()

	// Invalid from IDLE
	if _, err := svc.Transition(EventLinkDegraded, ""); err == nil {
		t.Fatal("expected error transitioning LINK_DEGRADED from IDLE")
	}
	// Disconnect from IDLE stays IDLE
	if st, err := svc.Transition(EventDisconnect, ""); err != nil || st.State != StateIdle {
		t.Fatalf("expected IDLE on disconnect from IDLE, got %s %v", st.State, err)
	}

	// CONNECTING -> invalid event, then disconnect
	_, _ = svc.Transition(EventConnectRequested, "")
	if _, err := svc.Transition(EventLinkRecovered, ""); err == nil {
		t.Fatal("expected error transitioning LINK_RECOVERED from CONNECTING")
	}
	if st, err := svc.Transition(EventDisconnect, ""); err != nil || st.State != StateIdle {
		t.Fatalf("expected IDLE on disconnect from CONNECTING, got %s %v", st.State, err)
	}

	// CONNECTED -> error -> RECONNECTING -> error -> IDLE
	_, _ = svc.Transition(EventConnectRequested, "")
	_, _ = svc.Transition(EventConnectSucceeded, "")
	if _, err := svc.Transition(EventConnectRequested, ""); err == nil {
		t.Fatal("expected error transitioning CONNECT_REQUESTED from CONNECTED")
	}
	if st, err := svc.Transition(EventConnectError, "rst"); err != nil || st.State != StateReconnecting {
		t.Fatalf("expected RECONNECTING on error from CONNECTED, got %s %v", st.State, err)
	}
	if _, err := svc.Transition(EventLinkDegraded, ""); err == nil {
		t.Fatal("expected error transitioning LINK_DEGRADED from RECONNECTING")
	}
	if st, err := svc.Transition(EventConnectError, "exhausted"); err != nil || st.State != StateIdle {
		t.Fatalf("expected IDLE on error from RECONNECTING, got %s %v", st.State, err)
	}

	// DEGRADED -> recovered, DEGRADED -> disconnect, RECONNECTING -> disconnect
	_, _ = svc.Transition(EventConnectRequested, "")
	_, _ = svc.Transition(EventConnectSucceeded, "")
	_, _ = svc.Transition(EventLinkDegraded, "loss")
	if _, err := svc.Transition(EventConnectRequested, ""); err == nil {
		t.Fatal("expected error transitioning CONNECT_REQUESTED from DEGRADED")
	}
	if st, err := svc.Transition(EventLinkRecovered, ""); err != nil || st.State != StateConnected {
		t.Fatalf("expected CONNECTED on LINK_RECOVERED, got %s %v", st.State, err)
	}
	_, _ = svc.Transition(EventLinkDegraded, "loss")
	if st, err := svc.Transition(EventDisconnect, ""); err != nil || st.State != StateIdle {
		t.Fatalf("expected IDLE on disconnect from DEGRADED, got %s %v", st.State, err)
	}
	_, _ = svc.Transition(EventConnectRequested, "")
	_, _ = svc.Transition(EventConnectSucceeded, "")
	_, _ = svc.Transition(EventConnectTimeout, "stall")
	if st, err := svc.Transition(EventDisconnect, ""); err != nil || st.State != StateIdle {
		t.Fatalf("expected IDLE on disconnect from RECONNECTING, got %s %v", st.State, err)
	}
}
