package core

import (
	"strings"
	"testing"

	"valtis-next/backend/state"
)

func TestCardStyleKeyParsingDividersAndRoundTripExport(t *testing.T) {
	bundle := strings.Join([]string{
		"valtis-divider://Игровые серверы?style=glow&font=wide&color=%23FF6B00",
		"vless://11111111-1111-1111-1111-111111111111@198.51.100.10:443?security=reality&pbk=demo&type=grpc&v_font=cyber&v_color=%2300FFAA&v_badge=25G&v_icon=FI#Finland-Game",
		"#--- AI и YouTube ---",
		"vless://22222222-2222-2222-2222-222222222222@198.51.100.11:443?security=tls&type=xhttp#US-AI",
	}, "\n")

	profiles, err := ParseSubscription(bundle)
	if err != nil {
		t.Fatalf("ParseSubscription with dividers failed: %v", err)
	}
	if len(profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(profiles))
	}

	p0 := profiles[0]
	if p0.Style == nil || p0.Style.SepStyle != "glow" || p0.Style.SepTitle != "Игровые серверы" || p0.Style.SepColor != "#FF6B00" {
		t.Fatalf("divider not attached cleanly to profile 0: %+v", p0.Style)
	}
	if p0.Style.Font != "cyber" || p0.Style.Accent != "#00FFAA" || p0.Style.Badge != "25G" || p0.CustomIcon != "flag:FI" {
		t.Fatalf("key v_* visual params mismatch: style=%+v icon=%q", p0.Style, p0.CustomIcon)
	}
	if p0.Outbound["transport"] == nil {
		t.Fatalf("expected gRPC transport parsed on VLESS outbound: %+v", p0.Outbound)
	}

	p1 := profiles[1]
	if p1.Style == nil || p1.Style.SepTitle != "AI и YouTube" || p1.Style.SepStyle != "glow" {
		t.Fatalf("comment divider #--- not attached to profile 1: %+v", p1.Style)
	}

	// SetProfileStyle + ExportProfileStyledURI round-trip
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if _, err := svc.ImportProfiles(bundle); err != nil {
		t.Fatal(err)
	}
	updated, err := svc.SetProfileStyle(p1.ID, CardStyle{
		Group:    "Стриминг",
		Font:     "mono",
		Accent:   "#A855F7",
		Badge:    "4K",
		SepStyle: "pill",
		SepTitle: "YouTube без рекламы",
		SepFont:  "italic",
		SepColor: "#F43F5E",
	})
	if err != nil || len(updated) != 2 {
		t.Fatalf("SetProfileStyle failed: %v", err)
	}
	exported, err := svc.ExportProfileStyledURI(p1.ID)
	if err != nil {
		t.Fatalf("ExportProfileStyledURI failed: %v", err)
	}
	reparsed, err := ParseURI(exported)
	if err != nil || reparsed.Style == nil || reparsed.Style.Badge != "4K" || reparsed.Style.SepStyle != "pill" || reparsed.Style.SepTitle != "YouTube без рекламы" || reparsed.Style.Font != "mono" {
		t.Fatalf("round-trip ExportProfileStyledURI mismatch: uri=%q style=%+v err=%v", exported, reparsed.Style, err)
	}
}
