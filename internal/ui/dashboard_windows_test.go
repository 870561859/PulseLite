package ui

import (
	"strings"
	"testing"
	"time"

	"pulselite/internal/gpu"
	"pulselite/internal/hardware"
	"pulselite/internal/settings"
	"pulselite/internal/stress"
)

type testRun struct {
	snap stress.Snapshot
	done chan error
}

func (r *testRun) StartedAt() time.Time      { return r.snap.ActiveAt }
func (r *testRun) Snapshot() stress.Snapshot { return r.snap }
func (r *testRun) Beat()                     {}
func (r *testRun) Stop()                     {}
func (r *testRun) Done() <-chan error        { return r.done }

func TestReview(t *testing.T) {
	d := dashboard{cards: []gpu.Adapter{{ID: "card"}}, enabled: [3]bool{true, false, true}}
	now := time.Now()
	m := hardware.Memory{Total: 8 << 30, Available: 4 << 30, CommitFree: 6 << 30}
	d.hover = graph
	d.cursorX = 215
	d.sample(hardware.Sample{At: now, CPU: 15, Mem: m})
	if d.cursorIndex() != 0 || d.inspecting() {
		t.Fatal("empty history must not hide current value")
	}
	d.start, d.lastGPU = now, now
	r := &testRun{done: make(chan error, 1), snap: stress.Snapshot{ActiveAt: now}}
	d.run = r
	d.runSeconds = 120
	for i := 1; i <= 120; i++ {
		r.snap.Dispatch += 9
		d.sample(hardware.Sample{At: now.Add(time.Second * time.Duration(i)), CPU: 50, Mem: m})
	}
	r.done <- nil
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
	d.sample(hardware.Sample{At: now, CPU: 50, Mem: m, GPU: map[string]float64{"card": 91}})
	if d.rows()[60].loads[2] != 91 {
		t.Fatal("adapter mismatch")
	}
	if !strings.Contains(string(csvContent(d.record)), ",50.00,50.00,,9.00,0,0,0,,,压测,0,,,\r\n") {
		t.Fatal("missing data must be blank in CSV")
	}
}

func TestSmokeControls(t *testing.T) {
	d := dashboard{mem: hardware.Memory{Total: 2 << 40, Available: 1500 << 30, CommitFree: 1500 << 30}, cards: []gpu.Adapter{{ID: "test"}}}
	d.maximum()
	if !d.full || d.enabled != [3]bool{true, true, true} || d.values != [3]int{100, settings.MaxMiB, 100} {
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

func TestPreparationAndPairedSamples(t *testing.T) {
	start := time.Now()
	r := &testRun{}
	d := dashboard{run: r, start: start, netRun: true, target: 128, enabled: [3]bool{true, true, false}}
	d.sample(hardware.Sample{At: start.Add(time.Second)})
	r.snap.Written = 128 * settings.MiB
	d.sample(hardware.Sample{At: start.Add(2 * time.Second)})
	r.snap.ActiveAt = start.Add(3 * time.Second)
	r.snap.Sent, r.snap.Received, r.snap.Working = 125000, 250000, 7
	d.sample(hardware.Sample{At: start.Add(4 * time.Second)})
	if d.record[0].phase != "内存填充" || d.record[1].phase != "等待对端" || d.record[2].phase != "压测" {
		t.Fatal("incorrect phases", d.record)
	}
	if v := d.record[2]; v.tx != 1 || v.rx != 2 || v.working != 7 {
		t.Fatal("incorrect activity", v)
	}
}

func TestNetworkSampleFollowsSelectedNIC(t *testing.T) {
	var d dashboard
	d.plan.Local.Index = 2
	now := time.Now()
	for i, index := range []int{2, 1, 2} {
		d.sample(hardware.Sample{At: now.Add(time.Duration(i) * time.Second), NIC: &hardware.NetworkCounts{Index: index, TX: uint64(i*i) * 125000}})
	}
	if d.live[0].tx != -1 || d.live[1].tx != -1 || d.live[2].tx != 2 {
		t.Fatal("mixed network adapters", d.live)
	}
}
