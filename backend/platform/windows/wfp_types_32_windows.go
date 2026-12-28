//go:build windows && (386 || arm)

package winplatform

import (
	"runtime"

	"golang.org/x/sys/windows"
)

// Verified against Windows 32-bit <fwpmu.h>/<fwpmtypes.h> ABI.
const (
	abiDisplayDataSize     = 8
	abiSessionSize         = 48
	abiByteBlobSize        = 8
	abiSubLayerSize        = 44
	abiValueSize           = 8
	abiFilterConditionSize = 28
	abiActionSize          = 20
	abiFilterSize          = 152

	abiFilterProviderContextOffset = 112
	abiFilterReservedOffset        = 128
	abiFilterIDOffset              = 136
	abiFilterEffectiveWeightOffset = 144
)

type fwpValue0 struct {
	Type  uint32
	Value uintptr
}

type fwpmFilterCondition0 struct {
	FieldKey       windows.GUID
	MatchType      uint32
	ConditionValue fwpValue0
}

type fwpmFilter0 struct {
	FilterKey           windows.GUID
	DisplayData         fwpmDisplayData0
	Flags               uint32
	ProviderKey         *windows.GUID
	ProviderData        fwpByteBlob
	LayerKey            windows.GUID
	SubLayerKey         windows.GUID
	Weight              fwpValue0
	NumFilterConditions uint32
	FilterCondition     *fwpmFilterCondition0
	Action              fwpmAction0
	_                   [4]byte      // Alignment padding after 20-byte FWPM_ACTION0 (offset 108 -> 112)
	ProviderContextKey  windows.GUID // 16-byte union with rawContext (offsets 112..127)
	Reserved            *windows.GUID
	_                   [4]byte // 8-byte alignment padding before FilterId uint64 (offset 132 -> 136)
	FilterId            uint64
	EffectiveWeight     fwpValue0
}

func callFilterDeleteByID(handle uintptr, id uint64) uint32 {
	if runtime.GOARCH == "arm" {
		// ARM32 AAPCS aligns 64-bit integer arguments to even register pairs (r0=handle, r1=pad, r2=lo, r3=hi).
		r, _, _ := procFwpmFilterDeleteById.Call(handle, 0, uintptr(id), uintptr(id>>32))
		return uint32(r)
	}
	r, _, _ := procFwpmFilterDeleteById.Call(handle, uintptr(id), uintptr(id>>32))
	return uint32(r)
}
