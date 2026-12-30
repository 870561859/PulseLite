package hardware

import (
	"encoding/binary"
	"math/bits"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	topology   = kernel.NewProc("GetLogicalProcessorInformationEx")
	groupCount = kernel.NewProc("GetActiveProcessorGroupCount")
	affinity   = kernel.NewProc("SetThreadGroupAffinity")
	getTimes   = kernel.NewProc("GetSystemTimes")
	kernel     = windows.NewLazySystemDLL("kernel32.dll")
)

type Group struct {
	Mask     uint64
	group    uint16
	reserved [3]uint16
}

// SYSTEM_LOGICAL_PROCESSOR_INFORMATION_EX(RelationGroup), Windows x64.
// Use actual active masks because logical IDs need not be contiguous.
func decodeGroups(buf []byte) []Group {
	if len(buf) < 32 || binary.LittleEndian.Uint32(buf) != 4 {
		return nil
	}
	size := int(binary.LittleEndian.Uint32(buf[4:]))
	n := int(binary.LittleEndian.Uint16(buf[10:]))
	if n == 0 || size > len(buf) || size < 32+48*n {
		return nil
	}
	groups := make([]Group, n)
	for i := range groups {
		row := buf[32+48*i:]
		mask := binary.LittleEndian.Uint64(row[40:])
		if mask == 0 || bits.OnesCount64(mask) != int(row[1]) {
			return nil
		}
		groups[i] = Group{Mask: mask, group: uint16(i)}
	}
	return groups
}

func Groups() []Group {
	var size uint32
	topology.Call(4, 0, uintptr(unsafe.Pointer(&size)))
	if size >= 32 && size < 1<<20 {
		buf := make([]byte, size)
		ok, _, _ := topology.Call(4, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if ok != 0 {
			if groups := decodeGroups(buf); len(groups) > 0 {
				return groups
			}
		}
	}
	n, _, _ := groupCount.Call()
	var groups []Group
	for i := 0; i < int(n); i++ {
		active := windows.GetActiveProcessorCount(uint16(i))
		if active > 0 && active <= 64 {
			groups = append(groups, Group{Mask: (uint64(1) << active) - 1, group: uint16(i)})
		}
	}
	if len(groups) == 0 {
		groups = []Group{{Mask: (uint64(1) << min(64, runtime.NumCPU())) - 1}}
	}
	return groups
}

// Bind sets the current OS thread affinity. The caller must lock that thread.
func (g Group) Bind() bool {
	ok, _, _ := affinity.Call(uintptr(windows.CurrentThread()), uintptr(unsafe.Pointer(&g)), 0)
	return ok != 0
}

// LogicalCount sums active bits, allowing sparse processor group masks.
func LogicalCount(groups []Group) int {
	n := 0
	for _, g := range groups {
		n += bits.OnesCount64(g.Mask)
	}
	return n
}

func CPUName() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		return "处理器"
	}
	defer key.Close()
	name, _, _ := key.GetStringValue("ProcessorNameString")
	name = strings.NewReplacer("(R)", "", "(TM)", "", " CPU", "", " Processor", "").Replace(name)
	return strings.Join(strings.Fields(name), " ")
}

type CPUTimes struct{ idle, kernel, user uint64 }

func (prev *CPUTimes) Read(groups []Group) float64 {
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

// GetSystemTimes covers only the calling thread's primary processor group
// on machines with >64 logical processors. The sampler owns a locked thread.
func allTimes(groups []Group) (CPUTimes, bool) {
	var total CPUTimes
	for _, g := range groups {
		if len(groups) > 1 && !g.Bind() {
			return CPUTimes{}, false
		}
		var t CPUTimes
		ok, _, _ := getTimes.Call(uintptr(unsafe.Pointer(&t.idle)), uintptr(unsafe.Pointer(&t.kernel)), uintptr(unsafe.Pointer(&t.user)))
		if ok == 0 {
			return CPUTimes{}, false
		}
		total.idle += t.idle
		total.kernel += t.kernel
		total.user += t.user
	}
	return total, true
}
