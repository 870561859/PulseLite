package main

import (
	"context"
	"errors"
	"runtime"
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

func TestLimit(t *testing.T) {
	for _, v := range []struct{ total, free, commit, limit int }{
		{8192, 500, 8000, 0}, {8192, 6000, 900, 0}, {8192, 1180, 6000, 128},
		{16384, 8192, 8000, 6976}, {65536, 50000, 63000, 48960},
	} {
		m := memory{uint64(v.total) * mib, uint64(v.free) * mib, uint64(v.commit) * mib}
		if got := m.limit(); got != v.limit {
			t.Errorf("limit %v got %d", v, got)
		}
	}
}
func TestPattern(t *testing.T) {
	data := make([]uint64, 1000)
	writePattern(data, 42)
	if verify(data, 42) != -1 {
		t.Fatal("bad pattern")
	}
	data[512] ^= 128
	if verify(data, 42) != 512 {
		t.Fatal("missed corruption")
	}
}
func TestRestoresMemory(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer stop()
	s := new(session)
	count := 0
	err := memoryTest(ctx, s, 64, func() memory { return memory{8 << 30, 5 << 30, 6 << 30} }, func() (block, error) {
		count++
		return block{make([]uint64, blockMiB*mib/8), func() { count-- }}, nil
	})
	if err != nil || count != 0 || s.checked.Load() == 0 {
		t.Fatal(err, count, s.checked.Load())
	}
}
func TestFailureCleanup(t *testing.T) {
	freed := false
	bad := errors.New("allocation failed")
	err := memoryTest(context.Background(), new(session), 64, func() memory { return memory{8 << 30, 5 << 30, 6 << 30} }, func() (block, error) {
		if freed {
			return block{}, bad
		}
		freed = true
		return block{make([]uint64, 100), func() { freed = false }}, nil
	})
	if !errors.Is(err, bad) || freed {
		t.Fatal("memory cleanup", err)
	}
}
func TestLifecycle(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	for _, mode := range []string{"timeout", "cancel", "failure"} {
		c := config{cpu: 25, duration: 120 * time.Millisecond}
		if mode != "timeout" {
			c.duration = time.Minute
		}
		if mode == "failure" {
			c.gpu = 30
		}
		s := launch(c, nil, func(context.Context, *session, int) error { return errors.New("gpu unavailable") })
		if mode == "cancel" {
			s.stop()
		}
		select {
		case err := <-s.done:
			if (err != nil) != (mode == "failure") {
				t.Fatal(mode, err)
			}
			if mode == "timeout" && time.Since(s.started) < c.duration {
				t.Fatal("premature timeout")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("worker didn't stop", mode)
		}
	}
}

func TestServerFill(t *testing.T) {
	m := memory{256 << 30, 249*1024*mib - 320*mib, 260 << 30}
	if m.limit() != 244*1024+704 || memoryLanes(112, m.limit()) != 28 {
		t.Fatal("unexpected server budget", m.limit())
	}
	data := make([]uint64, pageWords*8)
	markPages(data, 10)
	if checkPages(data, 10) != -1 {
		t.Fatal("page marker")
	}
	data[pageWords*3] ^= 4
	if checkPages(data, 10) != pageWords*3 {
		t.Fatal("missed damaged page")
	}
}
func TestFillSafetyStop(t *testing.T) {
	size := 64
	allocated, freed := 0, 0
	s := new(session)
	err := exerciseRAM(context.Background(), s, size, func() memory {
		free := uint64(4 << 30)
		if allocated >= 2 {
			free = 500 * mib
		}
		return memory{8 << 30, free, free}
	}, func() (block, error) { allocated++; return block{make([]uint64, 1024), func() { freed++ }}, nil }, 4, nil)
	if err == nil || freed != 2 || s.written.Load() != 0 || s.checked.Load() != 0 {
		t.Fatal(err, allocated, freed)
	}
}
func TestNoSoftwareGPU(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		vendor, device, flags uint32
		skip                  bool
	}{
		{"Microsoft Basic Render Driver", 0, 0, 0, true},
		{"Basic", 0x1414, 0x8c, 0, true}, {"other", 0, 0, 2, true},
		{"AMD", 0x1002, 1, 0, false}, {"integrated", 0x8086, 0, 0, false},
	} {
		if softwareAdapter(tc.name, tc.vendor, tc.device, tc.flags) != tc.skip {
			t.Fatal(tc)
		}
	}
}

func TestMemoryBeforeCPU(t *testing.T) {
	release := make(chan struct{})
	phase := make(chan struct{})
	started := make(chan struct{}, 1)
	cpu := func(ctx context.Context, s *session, _ int) error {
		if s.written.Load() != 64*mib || s.active.Load() == nil {
			return errors.New("premature CPU startup")
		}
		started <- struct{}{}
		<-ctx.Done()
		return nil
	}
	ram := func(ctx context.Context, s *session, _ int) error {
		s.touched.Store(64 * mib)
		s.written.Store(48 * mib)
		close(phase)
		select {
		case <-ctx.Done():
			return nil
		case <-release:
		}
		s.written.Store(64 * mib)
		<-ctx.Done()
		return nil
	}
	const duration = 120 * time.Millisecond
	s := launch(config{cpu: 100, ram: 64, cpuJob: cpu, duration: duration}, ram, nil)
	defer s.stop()
	<-phase
	select {
	case <-started:
		t.Fatal("CPU was active during fill")
	case err := <-s.done:
		t.Fatal("countdown included fill", err)
	case <-time.After(duration + 50*time.Millisecond):
	}
	if s.active.Load() != nil {
		t.Fatal("touching pages counted as full write")
	}
	close(release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("CPU did not start")
	}
	if err := <-s.done; err != nil || time.Since(*s.active.Load()) < duration {
		t.Fatal("premature termination", err)
	}
}

func TestInterruptedFill(t *testing.T) {
	for _, mode := range []string{"cancel", "allocation", "ui timeout"} {
		cpuStarted := make(chan struct{}, 1)
		ramReady := make(chan struct{})
		cpu := func(ctx context.Context, _ *session, _ int) error { cpuStarted <- struct{}{}; return nil }
		ram := func(ctx context.Context, s *session, _ int) error {
			close(ramReady)
			if mode == "allocation" {
				return errors.New("no headroom")
			}
			<-ctx.Done()
			return nil
		}
		s := launch(config{cpu: 100, cpuJob: cpu, ram: 128, watchdog: 100 * time.Millisecond, duration: time.Minute}, ram, nil)
		<-ramReady
		if mode == "cancel" {
			s.stop()
		}
		select {
		case err := <-s.done:
			if (err == nil) != (mode == "cancel") || len(cpuStarted) > 0 || s.active.Load() != nil {
				t.Fatal(mode, err)
			}
		case <-time.After(2 * time.Second):
			s.stop()
			t.Fatal("timeout", mode)
		}
	}
}
