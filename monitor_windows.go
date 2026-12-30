package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel     = windows.NewLazySystemDLL("kernel32.dll")
	memStatus  = kernel.NewProc("GlobalMemoryStatusEx")
	getTimes   = kernel.NewProc("GetSystemTimes")
	pdh        = windows.NewLazySystemDLL("pdh.dll")
	openQuery  = pdh.NewProc("PdhOpenQueryW")
	closeQuery = pdh.NewProc("PdhCloseQuery")
	addCounter = pdh.NewProc("PdhAddEnglishCounterW")
	collect    = pdh.NewProc("PdhCollectQueryData")
	getArray   = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

func wide(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func ramInfo() memory {
	var ms struct {
		length, load                                  uint32
		total, free, page, commit, virt, avail, extra uint64
	}
	ms.length = uint32(unsafe.Sizeof(ms))
	ok, _, _ := memStatus.Call(uintptr(unsafe.Pointer(&ms)))
	if ok == 0 {
		return memory{}
	}
	return memory{ms.total, ms.free, ms.commit}
}

func allocate() (block, error) {
	p, e := windows.VirtualAlloc(0, blockMiB*mib, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if e != nil {
		return block{}, fmt.Errorf("内存分配失败，已停止")
	}
	// VirtualAlloc returns an address in unmanaged memory. The size is fixed,
	// no Go pointers are stored there, and memoryTest owns it until free.
	return block{unsafe.Slice((*uint64)(unsafe.Pointer(p)), blockMiB*mib/8), func() { windows.VirtualFree(p, 0, windows.MEM_RELEASE) }}, nil
}

func ramTest(ctx context.Context, s *session, size int) error {
	groups := cpuGroups()
	lanes := memoryLanes(len(cpuWorkers(groups)), size)
	return exerciseRAM(ctx, s, size, ramInfo, allocate, lanes, func(i int) {
		runtime.LockOSThread()
		priority.Call(uintptr(windows.CurrentThread()), ^uintptr(0))
		if len(groups) > 1 {
			// Distribute first touch across groups, retaining the same threads for verification.
			groups[i%len(groups)].bind()
		}
	})
}

func cpuName() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		return "处理器"
	}
	defer key.Close()
	name, _, _ := key.GetStringValue("ProcessorNameString")
	name = strings.NewReplacer("(R)", "", "(TM)", "", " CPU", "", " Processor", "").Replace(name)
	return strings.Join(strings.Fields(name), " ")
}

type times struct{ idle, kernel, user uint64 }

func (prev *times) read(groups []cpuGroup) float64 {
	now, ok := allTimes(groups)
	if !ok {
		return -1
	}
	total := now.kernel + now.user - prev.kernel - prev.user
	idle := now.idle - prev.idle
	first := prev.kernel == 0
	*prev = now
	if first || total == 0 || idle > total {
		return -1
	}
	return 100 * float64(total-idle) / float64(total)
}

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
	if call(nil) != 0x800007d2 || bytes == 0 || bytes > 32*mib {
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

type sample struct {
	at  time.Time
	cpu float64
	mem memory
	gpu map[string]float64
}

type netCounts struct {
	index  int
	tx, rx uint64
}

var monitoredNIC atomic.Uint32
var latestNIC atomic.Pointer[netCounts]

func sampleNIC() {
	idx := monitoredNIC.Load()
	if idx == 0 {
		return
	}
	row := windows.MibIfRow2{InterfaceIndex: idx}
	if windows.GetIfEntry2Ex(0, &row) != nil {
		latestNIC.Store(nil)
		return
	}
	latestNIC.Store(&netCounts{int(idx), row.OutOctets, row.InOctets})
}
func monitor(out chan<- sample) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	groups := cpuGroups()
	var t times
	var meter gpuMeter
	t.read(groups)
	meter.open()
	defer func() {
		if meter.query != 0 {
			closeQuery.Call(meter.query)
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for range tick.C {
		sampleNIC()
		x := sample{time.Now(), t.read(groups), ramInfo(), meter.read()}
		select {
		case out <- x:
		default:
		}
	}
}
