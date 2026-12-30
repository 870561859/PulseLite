package main

import (
	"context"
	"encoding/binary"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if workerMode() {
		os.Exit(workerMain())
	}
	os.Exit(m.Run())
}

func TestWindows(t *testing.T) {
	m := ramInfo()
	if m.total == 0 {
		t.Fatal("no memory information")
	}
	b, err := allocate()
	if err != nil {
		t.Fatal(err)
	}
	b.data[len(b.data)-1] = 1
	b.free()
	t.Log(cpuName(), m)
	var times times
	times.read(cpuGroups())
	var p gpuMeter
	p.open()
	if p.query != 0 {
		defer closeQuery.Call(p.query)
	}
	time.Sleep(time.Second)
	t.Log("cpu", times.read(cpuGroups()), "gpu", p.read())
	cards := adapters()
	for _, a := range cards {
		defer a.ptr.release()
		t.Log(a)
	}
	if os.Getenv("PULSE_GPU_TEST") != "1" {
		return
	}
	if len(cards) == 0 {
		t.Fatal("no adapters")
	}
	s := new(session)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := cards[0].stress(ctx, s, 100); err != nil {
		t.Fatal(err)
	}
	if s.dispatch.Load() == 0 {
		t.Fatal("no completed work")
	}
	t.Log("completed", s.dispatch.Load())
}

func TestReview(t *testing.T) {
	d := dashboard{cards: []adapter{{id: "card"}}, enabled: [3]bool{true, false, true}}
	now := time.Now()
	m := memory{8 << 30, 4 << 30, 6 << 30}
	d.hover = graph
	d.cursorX = 215
	d.sample(sample{now, 15, m, nil})
	if d.cursorIndex() != 0 || d.inspecting() {
		t.Fatal("empty history must not hide current value")
	}
	d.start, d.lastGPU = now, now
	d.run = &session{done: make(chan error, 1)}
	d.run.active.Store(&now)
	d.runSeconds = 120
	for i := 1; i <= 120; i++ {
		d.run.dispatch.Add(9)
		d.sample(sample{now.Add(time.Second * time.Duration(i)), 50, m, nil})
	}
	d.run.done <- nil
	if !d.finish() || !d.review || d.cursorIndex() != 0 || len(d.rows()) != 120 {
		t.Fatal("missing first sample")
	}
	if d.rows()[0].dispatch != 9 || d.rows()[0].loads[2] != -1 {
		t.Fatal("GPU rate mistaken for utilization")
	}
	d.cursorX = 615
	if d.cursorIndex() != 119 {
		t.Fatal("missing last sample")
	}
	d.click(history, 0)
	if d.review || len(d.rows()) != 61 {
		t.Fatal("bad live window")
	}
	d.sample(sample{now, 50, m, map[string]float64{"card": 91}})
	if d.rows()[60].loads[2] != 91 {
		t.Fatal("adapter mismatch")
	}
	if !strings.Contains(string(csvContent(d.record)), ",50.00,50.00,,9.00,0,0,0,,,压测,0\r\n") {
		t.Fatal("missing data must be blank in CSV")
	}
}

func TestGPUEngines(t *testing.T) {
	items := []counterItem{
		{name: wide("pid_1_luid_0x00000000_0x0000ABCD_phys_0_eng_0_engtype_3D"), value: 40},
		{name: wide("pid_2_luid_0x00000000_0x0000abcd_phys_0_eng_0_engtype_3D"), value: 35},
		{name: wide("pid_1_luid_0x00000000_0x0000abcd_phys_0_eng_1_engtype_Copy"), value: 60},
		{name: wide("pid_2_luid_0x00000000_0x0000abcd_phys_0_eng_2_engtype_Copy"), value: 98, status: 4},
		{name: wide("pid_2_luid_0x00000000_0x00001234_phys_0_eng_0_engtype_3D"), value: 101},
	}
	got := aggregate(items)
	if len(got) != 2 || got["0x00000000_0x0000abcd"] != 75 || got["0x00000000_0x00001234"] != 100 {
		t.Fatal(got)
	}
}

func TestSmokeControls(t *testing.T) {
	d := dashboard{mem: memory{2 << 40, 1500 << 30, 1500 << 30}, cards: []adapter{{id: "test"}}}
	d.maximum()
	if !d.full || d.enabled != [3]bool{true, true, true} || d.values != [3]int{100, maxMiB, 100} {
		t.Fatal("maximum preset")
	}
	d.slide(1, 724)
	if d.full || d.values[1] != 64 {
		t.Fatal("manual slider")
	}
	d.openEditor(custom)
	for _, r := range "2h30m" {
		d.typeChar(r)
	}
	d.typeChar(13)
	if d.seconds != 9000 || d.duration != -1 {
		t.Fatal("custom duration")
	}
	d.openEditor(ramEdit)
	d.typeChar(8)
	d.editClick(back)
	if d.full || d.values[1] != 64 {
		t.Fatal("cancel edited old settings")
	}
	var line []point
	for i := 0; i < 86400; i++ {
		line = appendPoint(line, point{int32(i * 400 / 86400), int32(i % 100)})
	}
	if len(line) > 802 || line[0].y != 0 || line[1].y != 99 {
		t.Fatal("chart bounds")
	}
}

func TestCPUGroupLayout(t *testing.T) {
	data := make([]byte, 32+2*48)
	binary.LittleEndian.PutUint32(data, 4)
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)))
	binary.LittleEndian.PutUint16(data[10:], 2)
	data[33], data[81] = 64, 32
	binary.LittleEndian.PutUint64(data[72:], ^uint64(0))
	binary.LittleEndian.PutUint64(data[120:], 0xaaaaaaaaaaaaaaaa)
	if n := len(cpuWorkers(decodeGroups(data))); n != 96 {
		t.Fatalf("expected 96 CPUs across 2 groups, got %d", n)
	}
	if decodeGroups(data[:80]) != nil {
		t.Fatal("truncated group record accepted")
	}
}

func TestLimitedCPU(t *testing.T) {
	if os.Getenv("PULSE_LIMITED_CPU_TEST") != "1" {
		t.Skip("opt in to two short worker checks")
	}
	workers := cpuWorkers(cpuGroups())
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
	groups := cpuGroups()
	workers := cpuWorkers(groups)
	t.Log("groups", groups, "logical processors", len(workers))
	old := runtime.GOMAXPROCS(2)
	defer runtime.GOMAXPROCS(old)
	var prev times
	prev.read(groups)
	s := launch(config{cpu: 100, duration: 3 * time.Second, workers: workers, fill: fillers(groups)}, nil, nil)
	select {
	case e := <-s.done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("CPU load did not stop")
	}
	t.Logf("bound %d of %d, system busy %.1f%%", s.pinned.Load(), len(workers), prev.read(groups))
	if int(s.pinned.Load()) != len(workers) || runtime.GOMAXPROCS(0) != 2 {
		t.Fatal("incomplete binding or scheduler not restored")
	}
}

func TestVirtualMemorySweep(t *testing.T) {
	if os.Getenv("PULSE_RAM_TEST") != "1" {
		t.Skip("opt-in virtual memory test")
	}
	size := min(256, ramInfo().limit())
	if size < 64 {
		t.Skip("insufficient memory headroom")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	s := new(session)
	done := make(chan error, 1)
	go func() { done <- ramTest(ctx, s, size) }()
	start := time.Now()
	goal := uint64(size) * mib
	for s.touched.Load() != goal && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	t.Logf("touched %d MiB after %v", s.touched.Load()/mib, time.Since(start))
	for s.verified.Load() != goal && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	t.Logf("first write %d, verified %d MiB after %v", s.written.Load()/mib, s.verified.Load()/mib, time.Since(start))
	if s.touched.Load() != goal || s.written.Load() != goal || s.verified.Load() != goal {
		t.Fatal("incomplete sweep")
	}
}

func TestWorkerProcesses(t *testing.T) {
	if os.Getenv("PULSE_CHILD_TEST") != "1" {
		t.Skip("opt in to child process checks")
	}
	if ramInfo().limit() < 128 {
		t.Skip("system headroom")
	}
	for _, cancelEarly := range []bool{false, true} {
		s := launch(config{ram: 128, cpu: 20, cpuJob: processJob("CPU"), duration: 2 * time.Second, watchdog: 5 * time.Second}, processJob("RAM"), nil)
		if cancelEarly {
			time.Sleep(40 * time.Millisecond)
			s.stop()
		}
		select {
		case err := <-s.done:
			if err != nil {
				t.Fatal(err)
			}
			t.Log("cancel early", cancelEarly, "elapsed", time.Since(s.started), "written", s.written.Load()/mib, "verified", s.verified.Load()/mib, "pinned", s.pinned.Load())
			if cancelEarly {
				if s.pinned.Load() != 0 {
					t.Fatal("CPU started after cancellation")
				}
			} else if s.pinned.Load() == 0 || s.reportedThreads() == 0 || s.verified.Load() != 128*mib || s.active.Load() == nil || time.Since(*s.active.Load()) < 2*time.Second {
				t.Fatal("incomplete combined run")
			}
		case <-time.After(12 * time.Second):
			s.stop()
			t.Fatal("child did not terminate")
		}
	}
	t.Run("unresponsive window", func(t *testing.T) {
		const timeout = 2 * time.Second
		s := launch(config{ram: 128, cpu: 20, cpuJob: processJob("CPU"), duration: time.Minute, watchdog: timeout}, processJob("RAM"), nil)
		defer s.stop()
		// Service the UI timer until both children are active, then stop
		// updating it to simulate the window message loop stalling.
		for s.pinned.Load() == 0 {
			select {
			case err := <-s.done:
				t.Fatal("stopped before combined load", err)
			case <-time.After(50 * time.Millisecond):
				s.beat()
			}
			if time.Since(s.started) > 10*time.Second {
				t.Fatal("slow child startup")
			}
		}
		if s.written.Load() != 128*mib {
			t.Fatal("CPU started before RAM was filled")
		}
		s.beat()
		select {
		case err := <-s.done:
			stalled := time.Since(s.started) - time.Duration(s.heartbeat.Load())
			if err == nil || !strings.Contains(err.Error(), "未响应") || stalled < timeout {
				t.Fatal("unexpected shutdown", err, stalled)
			}
			t.Log("both children stopped after", stalled)
		case <-time.After(8 * time.Second):
			t.Fatal("children survived UI timeout")
		}
	})
}
