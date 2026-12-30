package stress

import (
	"os"
	"runtime"
	"testing"
	"time"

	"pulselite/internal/hardware"
)

func TestLimitedCPU(t *testing.T) {
	if os.Getenv("PULSE_LIMITED_CPU_TEST") != "1" {
		t.Skip("opt in to two short worker checks")
	}
	workers := cpuWorkers(hardware.Groups())
	workers = workers[:min(2, len(workers))]
	if len(workers) == 0 {
		t.Fatal("no CPU workers")
	}
	for _, duty := range []int{90, 100} {
		s := launch(config{cpu: duty, duration: 3 * time.Second, workers: workers}, nil, nil)
		select {
		case err := <-s.done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(6 * time.Second):
			s.stop()
			t.Fatal("worker shutdown timeout")
		}
		t.Logf("target %d%%, bound %d, active in last second %d", duty, s.pinned.Load(), s.workingThreads())
		if int(s.workingThreads()) != len(workers) || int(s.pinned.Load()) != len(workers) {
			t.Fatal("workers did not stay active")
		}
	}
}

func TestPinnedCPU(t *testing.T) {
	if os.Getenv("PULSE_CPU_TEST") != "1" {
		t.Skip("opt in to short full CPU load")
	}
	groups := hardware.Groups()
	workers := cpuWorkers(groups)
	t.Log("groups", groups, "logical processors", len(workers))
	old := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(old)
	var prev hardware.CPUTimes
	prev.Read(groups)
	s := launch(config{cpu: 100, duration: 3 * time.Second, workers: workers, fill: fillers(groups)}, nil, nil)
	select {
	case e := <-s.done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("CPU load did not stop")
	}
	t.Logf("bound %d of %d, system busy %.1f%%", s.pinned.Load(), len(workers), prev.Read(groups))
	if int(s.pinned.Load()) != len(workers) || runtime.GOMAXPROCS(0) != 2 {
		t.Fatal("incomplete binding or scheduler not restored")
	}
}
