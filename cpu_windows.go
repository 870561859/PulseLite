package main

import (
	"context"
	"encoding/binary"
	"math/bits"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	topology   = kernel.NewProc("GetLogicalProcessorInformationEx")
	groupCount = kernel.NewProc("GetActiveProcessorGroupCount")
	affinity   = kernel.NewProc("SetThreadGroupAffinity")
	priority   = kernel.NewProc("SetThreadPriority")
)

type cpuGroup struct {
	mask     uint64
	group    uint16
	reserved [3]uint16
}

// SYSTEM_LOGICAL_PROCESSOR_INFORMATION_EX(RelationGroup), Windows x64.
// Use actual active masks because logical IDs need not be contiguous.
func decodeGroups(buf []byte) []cpuGroup {
	if len(buf) < 32 || binary.LittleEndian.Uint32(buf) != 4 {
		return nil
	}
	size := int(binary.LittleEndian.Uint32(buf[4:]))
	n := int(binary.LittleEndian.Uint16(buf[10:]))
	if n == 0 || size > len(buf) || size < 32+48*n {
		return nil
	}
	groups := make([]cpuGroup, n)
	for i := range groups {
		row := buf[32+48*i:]
		mask := binary.LittleEndian.Uint64(row[40:])
		if mask == 0 || bits.OnesCount64(mask) != int(row[1]) {
			return nil
		}
		groups[i] = cpuGroup{mask: mask, group: uint16(i)}
	}
	return groups
}
func cpuGroups() []cpuGroup {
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
	var groups []cpuGroup
	for i := 0; i < int(n); i++ {
		active := windows.GetActiveProcessorCount(uint16(i))
		if active > 0 && active <= 64 {
			groups = append(groups, cpuGroup{mask: (uint64(1) << active) - 1, group: uint16(i)})
		}
	}
	if len(groups) == 0 {
		groups = []cpuGroup{{mask: (uint64(1) << min(64, runtime.NumCPU())) - 1}}
	}
	return groups
}

func (g cpuGroup) bind() bool {
	ok, _, _ := affinity.Call(uintptr(windows.CurrentThread()), uintptr(unsafe.Pointer(&g)), 0)
	return ok != 0
}
func sleepCPU(d time.Duration) {
	// A pinned worker sleeps on its own OS thread. No per-cycle Go timer
	// allocation or common wake-up queue for hundreds of workers.
	windows.SleepEx(uint32((d+time.Millisecond-1)/time.Millisecond), false)
}

func (g cpuGroup) worker(ctx context.Context, s *session, duty, slot int) error {
	// Return with the thread locked. Go retires this OS thread on goroutine
	// exit so its single-CPU affinity can never leak to the UI or the sampler.
	runtime.LockOSThread()
	if g.bind() {
		s.pinned.Add(1)
	}
	// Let the display, GPU submission and network I/O run ahead of the
	// arithmetic workers when all logical processors are occupied.
	priority.Call(uintptr(windows.CurrentThread()), ^uintptr(0))
	return burnSlot(ctx, s, duty, slot, sleepCPU)
}

// Only at full duty, one extra low-priority worker per group can run
// in scheduling gaps. These workers do not count toward pin coverage.
func fillers(groups []cpuGroup) []workload {
	var all []workload
	for _, g := range groups {
		all = append(all, func(ctx context.Context, s *session, duty int) error {
			runtime.LockOSThread()
			if !g.bind() {
				return nil
			}
			priority.Call(uintptr(windows.CurrentThread()), ^uintptr(1))
			return burn(ctx, s, duty)
		})
	}
	return all
}
func cpuWorkers(groups []cpuGroup) []workload {
	var workers []workload
	for _, g := range groups {
		for mask := g.mask; mask != 0; mask &= mask - 1 {
			one := cpuGroup{group: g.group, mask: mask & -mask}
			slot := len(workers)
			workers = append(workers, func(ctx context.Context, s *session, duty int) error {
				return one.worker(ctx, s, duty, slot)
			})
		}
	}
	return workers
}

// GetSystemTimes covers only the calling thread's primary processor group
// on machines with >64 logical processors. The sampler owns a locked thread.
func allTimes(groups []cpuGroup) (times, bool) {
	var total times
	for _, g := range groups {
		if len(groups) > 1 && !g.bind() {
			return times{}, false
		}
		var t times
		ok, _, _ := getTimes.Call(uintptr(unsafe.Pointer(&t.idle)), uintptr(unsafe.Pointer(&t.kernel)), uintptr(unsafe.Pointer(&t.user)))
		if ok == 0 {
			return times{}, false
		}
		total.idle += t.idle
		total.kernel += t.kernel
		total.user += t.user
	}
	return total, true
}
