package stress

import (
	"context"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

func (s *Session) workingThreads() int32 {
	cutoff := int64(time.Since(s.started) - time.Second)
	var count int32
	for i := range s.lastWork {
		if last := s.lastWork[i].Load(); last > 0 && last >= cutoff {
			count++
		}
	}
	return count
}

func (s *Session) reportedThreads() int32 {
	if last := s.lastReport.Load(); last == 0 || time.Since(s.started)-time.Duration(last) > time.Second {
		return 0
	}
	return s.recentCPU.Load()
}

func (c config) localCPU(ctx context.Context, s *Session, duty int) error {
	old := runtime.GOMAXPROCS(0)
	var wg sync.WaitGroup
	run := func(f workload) {
		wg.Add(1)
		go func() { defer wg.Done(); f(ctx, s, duty) }()
	}
	if len(c.workers) == 0 {
		for i := 0; i < old; i++ {
			run(burn)
		}
	} else {
		slots := len(c.workers) + len(c.fill) + 4
		if slots > old {
			runtime.GOMAXPROCS(slots)
			defer runtime.GOMAXPROCS(old)
		}
		for _, worker := range c.workers {
			run(worker)
		}
		if duty == 100 {
			for _, f := range c.fill {
				run(f)
			}
		}
	}
	wg.Wait()
	return nil
}

// Stagger idle windows across logical processors. Use the absolute phase
// of a shared clock so a late wake-up cannot shift future windows.
const cpuPeriod = 500 * time.Millisecond

func idleWindow(elapsed time.Duration, slot, count, duty int) time.Duration {
	if duty >= 100 {
		return 0
	}
	offset := cpuPeriod * time.Duration(slot) / time.Duration(count)
	phase := (elapsed + offset) % cpuPeriod
	if phase < cpuPeriod*time.Duration(duty)/100 {
		return 0
	}
	return cpuPeriod - phase
}

var sink atomic.Uint64

func burn(ctx context.Context, s *Session, duty int) error {
	return burnSlot(ctx, s, duty, -1, time.Sleep)
}

func burnSlot(ctx context.Context, s *Session, duty, slot int, sleep func(time.Duration)) error {
	count := max(1, len(s.lastWork))
	var last time.Duration
	x, y, z := 1.1, 1.2, 1.3
	for ctx.Err() == nil {
		elapsed := time.Since(s.started)
		if idle := idleWindow(elapsed, max(slot, 0), count, duty); idle > 0 {
			sleep(min(idle, 50*time.Millisecond))
			continue
		}
		for i := 0; i < 16384; i++ {
			x = math.Sqrt(x*1.01 + y)
			y = math.Sqrt(y*1.02 + z)
			z = math.Sqrt(z*1.03 + x)
		}
		if last == 0 || elapsed-last >= 25*time.Millisecond {
			sink.Store(math.Float64bits(x + y + z))
			if slot >= 0 {
				s.lastWork[slot].Store(int64(elapsed))
			}
			last = elapsed
		}
	}
	return nil
}
