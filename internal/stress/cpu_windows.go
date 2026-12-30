package stress

import (
	"context"
	"runtime"
	"time"

	"golang.org/x/sys/windows"

	"pulselite/internal/hardware"
)

var priority = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadPriority")

func sleepCPU(d time.Duration) {
	// A pinned worker sleeps on its own OS thread. No per-cycle Go timer
	// allocation or common wake-up queue for hundreds of workers.
	windows.SleepEx(uint32((d+time.Millisecond-1)/time.Millisecond), false)
}

func runCPU(g hardware.Group, ctx context.Context, s *Session, duty, slot int) error {
	// Return with the thread locked. Go retires this OS thread on goroutine
	// exit so its single-CPU affinity can never leak to the UI or the sampler.
	runtime.LockOSThread()
	if g.Bind() {
		s.pinned.Add(1)
	}
	// Let the display, GPU submission and network I/O run ahead of the
	// arithmetic workers when all logical processors are occupied.
	priority.Call(uintptr(windows.CurrentThread()), ^uintptr(0))
	return burnSlot(ctx, s, duty, slot, sleepCPU)
}

// Only at full duty, one extra low-priority worker per group can run
// in scheduling gaps. These workers do not count toward pin coverage.
func fillers(groups []hardware.Group) []workload {
	var all []workload
	for _, g := range groups {
		all = append(all, func(ctx context.Context, s *Session, duty int) error {
			runtime.LockOSThread()
			if !g.Bind() {
				return nil
			}
			priority.Call(uintptr(windows.CurrentThread()), ^uintptr(1))
			return burn(ctx, s, duty)
		})
	}
	return all
}

func cpuWorkers(groups []hardware.Group) []workload {
	var workers []workload
	for _, g := range groups {
		for mask := g.Mask; mask != 0; mask &= mask - 1 {
			one := g
			one.Mask = mask & -mask
			slot := len(workers)
			workers = append(workers, func(ctx context.Context, s *Session, duty int) error {
				return runCPU(one, ctx, s, duty, slot)
			})
		}
	}
	return workers
}
