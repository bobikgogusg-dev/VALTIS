//go:build windows

package winplatform

import (
	"testing"
	"unsafe"
)

// TestWFPWindowsABILayout verifies every WFP struct size and critical field offset against
// the exact Microsoft Windows C ABI measured from <fwpmu.h>/<fwpmtypes.h>.
func TestWFPWindowsABILayout(t *testing.T) {
	if got := unsafe.Sizeof(fwpmDisplayData0{}); got != abiDisplayDataSize {
		t.Fatalf("sizeof(fwpmDisplayData0) = %d, want %d", got, abiDisplayDataSize)
	}
	if got := unsafe.Sizeof(fwpmSession0{}); got != abiSessionSize {
		t.Fatalf("sizeof(fwpmSession0) = %d, want %d", got, abiSessionSize)
	}
	if got := unsafe.Sizeof(fwpByteBlob{}); got != abiByteBlobSize {
		t.Fatalf("sizeof(fwpByteBlob) = %d, want %d", got, abiByteBlobSize)
	}
	if got := unsafe.Sizeof(fwpmSubLayer0{}); got != abiSubLayerSize {
		t.Fatalf("sizeof(fwpmSubLayer0) = %d, want %d", got, abiSubLayerSize)
	}
	if got := unsafe.Sizeof(fwpValue0{}); got != abiValueSize {
		t.Fatalf("sizeof(fwpValue0) = %d, want %d", got, abiValueSize)
	}
	if got := unsafe.Sizeof(fwpV4AddrAndMask{}); got != 8 {
		t.Fatalf("sizeof(fwpV4AddrAndMask) = %d, want 8", got)
	}
	if got := unsafe.Sizeof(fwpV6AddrAndMask{}); got != 17 {
		t.Fatalf("sizeof(fwpV6AddrAndMask) = %d, want 17", got)
	}
	if got := unsafe.Sizeof(fwpmFilterCondition0{}); got != abiFilterConditionSize {
		t.Fatalf("sizeof(fwpmFilterCondition0) = %d, want %d", got, abiFilterConditionSize)
	}
	if got := unsafe.Sizeof(fwpmAction0{}); got != abiActionSize {
		t.Fatalf("sizeof(fwpmAction0) = %d, want %d", got, abiActionSize)
	}
	if got := unsafe.Sizeof(fwpmFilter0{}); got != abiFilterSize {
		t.Fatalf("sizeof(fwpmFilter0) = %d, want %d", got, abiFilterSize)
	}

	var flt fwpmFilter0
	if got := unsafe.Offsetof(flt.ProviderContextKey); got != abiFilterProviderContextOffset {
		t.Fatalf("offsetof(fwpmFilter0.ProviderContextKey) = %d, want %d", got, abiFilterProviderContextOffset)
	}
	if got := unsafe.Offsetof(flt.Reserved); got != abiFilterReservedOffset {
		t.Fatalf("offsetof(fwpmFilter0.Reserved) = %d, want %d", got, abiFilterReservedOffset)
	}
	if got := unsafe.Offsetof(flt.FilterId); got != abiFilterIDOffset {
		t.Fatalf("offsetof(fwpmFilter0.FilterId) = %d, want %d", got, abiFilterIDOffset)
	}
	if got := unsafe.Offsetof(flt.EffectiveWeight); got != abiFilterEffectiveWeightOffset {
		t.Fatalf("offsetof(fwpmFilter0.EffectiveWeight) = %d, want %d", got, abiFilterEffectiveWeightOffset)
	}

	// Verify critical FWP_DATA_TYPE enum values match <fwptypes.h>
	if fwpV4AddrMask != 256 || fwpV6AddrMask != 257 {
		t.Fatalf("FWP addr mask enum mismatch: v4=%d v6=%d", fwpV4AddrMask, fwpV6AddrMask)
	}
}
