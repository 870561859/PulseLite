package hardware

import (
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"pulselite/internal/settings"
)

var (
	pdh        = windows.NewLazySystemDLL("pdh.dll")
	openQuery  = pdh.NewProc("PdhOpenQueryW")
	closeQuery = pdh.NewProc("PdhCloseQuery")
	addCounter = pdh.NewProc("PdhAddEnglishCounterW")
	collect    = pdh.NewProc("PdhCollectQueryData")
	getArray   = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

func wide(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

type gpuMeter struct{ query, counter uintptr }

func (m *gpuMeter) open() {
	if addCounter.Find() != nil {
		return
	}
	if hr, _, _ := openQuery.Call(0, 0, uintptr(unsafe.Pointer(&m.query))); hr != 0 {
		return
	}
	hr, _, _ := addCounter.Call(m.query, uintptr(unsafe.Pointer(wide(`\GPU Engine(*)\Utilization Percentage`))), 0, uintptr(unsafe.Pointer(&m.counter)))
	if hr != 0 {
		m.counter = 0
		return
	}
	collect.Call(m.query)
}

// Windows exposes one counter per process and engine. Sum processes
// sharing an engine, then take the busiest engine of each adapter.
func (m *gpuMeter) read() map[string]float64 {
	if m.counter == 0 {
		return nil
	}
	if hr, _, _ := collect.Call(m.query); hr != 0 {
		return nil
	}
	var bytes, n uint32
	call := func(p *byte) uint32 {
		hr, _, _ := getArray.Call(m.counter, 0x200, uintptr(unsafe.Pointer(&bytes)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(p)))
		return uint32(hr)
	}
	if call(nil) != 0x800007d2 || bytes == 0 || bytes > 32*settings.MiB {
		return nil
	}
	buf := make([]byte, bytes)
	if call(&buf[0]) != 0 || int(n) > len(buf)/int(unsafe.Sizeof(counterItem{})) {
		return nil
	}
	out := aggregate(unsafe.Slice((*counterItem)(unsafe.Pointer(&buf[0])), n))
	runtime.KeepAlive(buf)
	return out
}

type counterItem struct {
	name        *uint16
	status, pad uint32
	value       float64
}

func aggregate(items []counterItem) map[string]float64 {
	engines := map[string]float64{}
	for _, it := range items {
		if it.status > 1 || it.name == nil {
			continue
		}
		name := strings.ToLower(windows.UTF16PtrToString(it.name))
		if _, suffix, ok := strings.Cut(name, "_luid_"); ok {
			engines[suffix] += it.value
		}
	}

	out := map[string]float64{}
	for k, v := range engines {
		if id, _, ok := strings.Cut(k, "_phys_"); ok {
			out[id] = max(out[id], min(100, v))
		}
	}
	return out
}
