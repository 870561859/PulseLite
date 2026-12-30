package stress

import (
	"testing"
	"time"
)

func TestStaggeredCPU(t *testing.T) {
	// Sweep a complete cycle and a later one. A late wakeup may skip
	// a slice, but must not move the worker's next scheduled idle window.
	const threads = 112
	for _, duty := range []int{10, 50, 90, 95, 100} {
		for now := time.Duration(0); now < cpuPeriod; now += time.Millisecond {
			busy := 0
			for slot := 0; slot < threads; slot++ {
				d := idleWindow(now, slot, threads, duty)
				if d != idleWindow(now+23*time.Hour, slot, threads, duty) {
					t.Fatal("phase drift")
				}
				if d == 0 {
					busy++
				} else if d < 0 || d > cpuPeriod*time.Duration(100-duty)/100 {
					t.Fatal("invalid sleep", d)
				}
			}
			if busy < threads*duty/100 || busy > (threads*duty+99)/100 {
				t.Fatalf("duty %d at %v has %d active slots", duty, now, busy)
			}
		}
	}
}

func TestCPUProgressExpires(t *testing.T) {
	s := newSession(3)
	s.started = time.Now().Add(-4 * time.Second)
	s.pinned.Store(3)
	s.lastWork[0].Store(int64(2 * time.Second))
	s.lastWork[1].Store(int64(4 * time.Second))
	if s.workingThreads() != 1 {
		t.Fatal("stale or idle thread counted")
	}
	s.recentCPU.Store(s.workingThreads())
	s.lastReport.Store(int64(4 * time.Second))
	if s.reportedThreads() != 1 {
		t.Fatal("missing activity")
	}
	s.lastReport.Store(int64(2 * time.Second))
	if s.reportedThreads() != 0 {
		t.Fatal("stale child report")
	}
}
