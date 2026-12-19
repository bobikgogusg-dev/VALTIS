//go:build windows && (amd64 || arm64)

package winplatform

import "golang.org/x/sys/windows"

// Verified against MinGW64 <fwpmu.h>/<fwpmtypes.h> 64-bit Windows ABI.
const (
	abiDisplayDataSize     = 16
	abiSessionSize         = 72
	abiByteBlobSize        = 16
	abiSubLayerSize        = 72
	abiValueSize           = 16
	abiFilterConditionSize = 40
	abiActionSize          = 20
	abiFilterSize          = 200

	abiFilterProviderContextOffset = 152
	abiFilterReservedOffset        = 168
	abiFilterIDOffset              = 176
	abiFilterEffectiveWeightOffset = 184
)

type fwpValue0 struct {
	Type  uint32
	_     uint32
	Value uintptr
}

type fwpmFilterCondition0 struct {
	FieldKey       windows.GUID
	MatchType      uint32
	_              uint32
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
	_                   [4]byte      // 8-byte alignment padding after 20-byte FWPM_ACTION0 (offset 148 -> 152)
	ProviderContextKey  windows.GUID // 16-byte union with rawContext (offsets 152..167)
	Reserved            *windows.GUID
	FilterId            uint64
	EffectiveWeight     fwpValue0
}

func callFilterDeleteByID(handle uintptr, id uint64) uint32 {
	r, _, _ := procFwpmFilterDeleteById.Call(handle, uintptr(id))
	return uint32(r)
}
