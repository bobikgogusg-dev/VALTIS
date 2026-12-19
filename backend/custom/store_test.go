package custom

import (
	"testing"
	"time"
)

func TestCustomStoreOverridesOrderGroupsExportImportAnd7DayRestore(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1_700_000_000, 0)
	st := NewStore(dir)
	st.nowFn = func() time.Time { return now }

	// 1. Rename + tags + group persisted in user_overrides.json
	if err := st.SetOverride("loc-1", LocationOverride{
		CustomName: "Моя Варшава",
		Tags:       []string{"VIP", "Игры", "vip"},
		Group:      "Европа",
	}); err != nil {
		t.Fatalf("SetOverride: %v", err)
	}
	if err := st.AddGroup("Стриминг"); err != nil {
		t.Fatalf("AddGroup: %v", err)
	}
	if err := st.SetOrder([]string{"loc-2", "loc-1"}); err != nil {
		t.Fatalf("SetOrder: %v", err)
	}

	// Reload from disk (simulates restart & subscription refresh survival - Invariant #16)
	st2 := NewStore(dir)
	st2.nowFn = func() time.Time { return now }
	ov, ok := st2.GetOverride("loc-1")
	if !ok || ov.CustomName != "Моя Варшава" || len(ov.Tags) != 2 || ov.Group != "Европа" {
		t.Fatalf("reloaded override mismatch: %+v", ov)
	}
	if len(st2.Groups()) != 2 || len(st2.Order()) != 2 || st2.Order()[0] != "loc-2" {
		t.Fatalf("reloaded groups/order mismatch: groups=%v order=%v", st2.Groups(), st2.Order())
	}
	if len(st2.AllOverrides()) != 1 {
		t.Fatalf("expected 1 override")
	}

	// 2. Export / Import JSON round-trip
	exported, err := st2.ExportJSON()
	if err != nil || exported == "" {
		t.Fatalf("ExportJSON: %v", err)
	}
	st3 := NewStore(t.TempDir())
	if err := st3.ImportJSON(exported); err != nil {
		t.Fatalf("ImportJSON: %v", err)
	}
	if ov3, ok := st3.GetOverride("loc-1"); !ok || ov3.CustomName != "Моя Варшава" {
		t.Fatalf("imported override mismatch: %+v", ov3)
	}
	if err := st3.ImportJSON("{bad"); err == nil {
		t.Fatalf("expected error on bad json")
	}

	// Clear override when empty
	_ = st2.SetOverride("loc-1", LocationOverride{})
	if _, ok := st2.GetOverride("loc-1"); ok {
		t.Fatalf("empty override should be deleted")
	}

	// 3. 7-day deleted_cache.json archive, restore, and expiration (Invariant #17)
	if err := st2.ArchiveDeleted([]DeletedLocation{
		{ID: "del-old", Name: "Old Node", Protocol: "vless", Address: "1.2.3.4", Port: 443, RawURI: "vless://u@1.2.3.4:443#Old", DeletedAt: now.Add(-8 * 24 * time.Hour)},
		{ID: "del-fresh", Name: "Fresh Node", Protocol: "vless", Address: "2.2.2.2", Port: 443, RawURI: "vless://u@2.2.2.2:443#Fresh", DeletedAt: now},
	}); err != nil {
		t.Fatalf("ArchiveDeleted: %v", err)
	}
	delList := st2.ListDeleted()
	if len(delList) != 1 || delList[0].ID != "del-fresh" {
		t.Fatalf("expected only fresh deleted item (<7d), got %+v", delList)
	}
	restored, err := st2.Restore([]string{"del-fresh"})
	if err != nil || len(restored) != 1 || restored[0].ID != "del-fresh" {
		t.Fatalf("Restore failed: %+v err=%v", restored, err)
	}
	if len(st2.ListDeleted()) != 0 {
		t.Fatalf("expected deleted cache empty after restore")
	}
}
