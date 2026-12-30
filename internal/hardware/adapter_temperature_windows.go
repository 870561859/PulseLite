package hardware

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	graphics     = windows.NewLazySystemDLL("gdi32.dll")
	openLUID     = graphics.NewProc("D3DKMTOpenAdapterFromLuid")
	queryAdapter = graphics.NewProc("D3DKMTQueryAdapterInfo")
	closeAdapter = graphics.NewProc("D3DKMTCloseAdapter")
)

// D3DKMT_ADAPTER_PERFDATA from d3dkmthk.h, Windows x64.
type adapterPerfData struct {
	physicalIndex                                       uint32
	memoryFreq, maxFreq, overclockFreq, bandwidth, pcie uint64
	fanRPM, power, temperature                          uint32
	powerOverride                                       byte
}

type adapterHandle struct{ low, high, handle uint32 }

func parseLUID(id string) (adapterHandle, bool) {
	var a adapterHandle
	n, err := fmt.Sscanf(id, "0x%x_0x%x", &a.high, &a.low)
	return a, n == 2 && err == nil && fmt.Sprintf("0x%08x_0x%08x", a.high, a.low) == id
}

func adapterTemperature(id string) Celsius {
	if id == "" || openLUID.Find() != nil || queryAdapter.Find() != nil || closeAdapter.Find() != nil {
		return 0
	}
	// Use the same high/low LUID as DXGI and the PDH utilization counters.
	a, ok := parseLUID(id)
	if !ok {
		return 0
	}
	if status, _, _ := openLUID.Call(uintptr(unsafe.Pointer(&a))); int32(status) < 0 || a.handle == 0 {
		return 0
	}
	defer closeAdapter.Call(uintptr(unsafe.Pointer(&a.handle)))
	const adapterPerfDataQuery = 62
	var data adapterPerfData
	q := struct {
		handle, kind uint32
		data         *adapterPerfData
		size         uint32
	}{a.handle, adapterPerfDataQuery, &data, uint32(unsafe.Sizeof(data))}
	if status, _, _ := queryAdapter.Call(uintptr(unsafe.Pointer(&q))); int32(status) < 0 {
		return 0
	}
	return celsius(float64(data.temperature) / 10)
}
