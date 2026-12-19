package custom

import "testing"

func TestCustomizationModesAndProviderLock(t *testing.T) {
	ctrl := NewModeController()
	if st := ctrl.State(); st.Mode != ModeUser || !st.CanEditBrand || !st.CanEditLocations || !st.SafeDefaultsReady {
		t.Fatalf("expected default ModeUser with full edit permissions, got %+v", st)
	}

	stPart, err := ctrl.SetMode(ModePartialProvider)
	if err != nil || stPart.CanEditBrand || !stPart.CanEditLocations || !stPart.CanEditSettings {
		t.Fatalf("partial provider mode permissions mismatch: %+v err=%v", stPart, err)
	}

	stFull, err := ctrl.SetMode(ModeFullProvider)
	if err != nil || stFull.CanEditBrand || stFull.CanEditLocations || stFull.CanEditProtocols || stFull.CanEditSettings {
		t.Fatalf("full provider mode must lock all editable areas, got %+v err=%v", stFull, err)
	}

	// Unknown falls back to ModeUser
	stDef, _ := ctrl.SetMode("unknown")
	if stDef.Mode != ModeUser {
		t.Fatalf("expected fallback ModeUser, got %+v", stDef)
	}

	// Provider lock prevents user switch
	ctrl.ApplyProviderMode(ModeFullProvider, true)
	if _, err := ctrl.SetMode(ModeUser); err == nil {
		t.Fatalf("expected provider lock error")
	}
	// ApplyProviderMode invalid fallback
	stInv := ctrl.ApplyProviderMode("bad", false)
	if stInv.Mode != ModePartialProvider {
		t.Fatalf("expected fallback ModePartialProvider, got %+v", stInv)
	}
}
