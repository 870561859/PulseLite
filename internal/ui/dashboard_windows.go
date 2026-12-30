// Package ui owns the native Windows message loop, dashboard and results view.
package ui

import (
	"context"
	"time"

	"pulselite/internal/gpu"
	"pulselite/internal/hardware"
	"pulselite/internal/network"
	"pulselite/internal/stress"
)

// The window owns dashboard state. Background workers only expose snapshots.
type activeRun interface {
	StartedAt() time.Time
	Snapshot() stress.Snapshot
	Beat()
	Stop()
	Done() <-chan error
}

type dashboard struct {
	// Hardware enumeration and sampling.
	monitor         hardware.Monitor
	cpu             string
	groups, threads int
	cards           []gpu.Adapter
	devices         []network.NIC
	mem             hardware.Memory

	// User selections and input state.
	enabled                     [3]bool
	values                      [3]int
	full                        bool
	selected, duration, seconds int
	plan                        network.Plan
	netOn                       bool
	input                       editor
	hover, drag, cursorX        int

	// Connection and test lifecycle.
	pending                 chan connected
	abort                   context.CancelFunc
	run                     activeRun
	stopping                bool
	start, activeStart, end time.Time
	runSeconds, runRate     int
	netRun                  bool
	target, ramLimit        int
	testedCard              int
	resultNIC               network.NIC

	// Live samples and review.
	live, record                 []reading
	review                       bool
	meter, previous              traffic
	lastGPU                      time.Time
	lastCount                    uint64
	status                       string
	peaks                        [3]float64
	tempPeaks                    temperatures
	showTemps                    bool
	covered, firstWrite, checked uint64
	bound                        int
}

func (d *dashboard) snapshot() stress.Snapshot {
	if d.run == nil {
		return stress.Snapshot{}
	}
	return d.run.Snapshot()
}

var lengths = []int{30, 60, 300, 900}
var labels = []string{"30 秒", "1 分钟", "5 分钟", "15 分钟"}

const (
	none          = 0
	toggle        = 1
	slider        = 4
	length        = 7
	action        = 11
	all           = 12
	help          = 13
	save          = 14
	change        = 15
	graph         = 16
	history       = 17
	custom        = 18
	ramEdit       = 19
	networkToggle = 20
	netEdit       = 21
	fullLoad      = 22
	switchChart   = 23
)

var regions = map[int]box{
	toggle: {718, 161, 290, 32}, toggle + 1: {718, 233, 145, 32}, toggle + 2: {718, 305, 290, 32},
	slider: {718, 193, 290, 35}, slider + 1: {718, 265, 290, 35}, slider + 2: {718, 337, 290, 35},
	action: {718, 576, 290, 54}, all: {943, 104, 67, 36}, fullLoad: {840, 104, 96, 36}, help: {918, 20, 114, 36},
	switchChart: {134, 87, 100, 32}, history: {244, 87, 100, 32}, save: {535, 632, 120, 36}, change: {570, 377, 87, 32}, graph: {213, 166, 404, 437},
	networkToggle: {718, 378, 135, 40}, netEdit: {854, 378, 154, 40},
	custom: {850, 452, 158, 39}, ramEdit: {865, 232, 143, 34},
}

func newDashboard() *dashboard {
	d := &dashboard{
		cpu: hardware.CPUName(), cards: gpu.Adapters(), mem: hardware.ReadMemory(),
		seconds: 30, cursorX: -1,
	}
	for i, a := range d.cards {
		if a.VRAM > d.card().VRAM {
			d.selected = i
		}
	}
	d.monitor.SelectGPU(d.card().ID)
	groups := hardware.Groups()
	d.groups, d.threads = len(groups), hardware.LogicalCount(groups)
	d.devices = network.Interfaces()
	d.plan = network.Plan{Host: true, Mbps: 100000}
	if len(d.devices) > 0 {
		d.plan.Local = d.devices[0]
		d.monitor.SelectNIC(d.plan.Local.Index)
	}
	d.maximum()
	for i := range lengths {
		regions[length+i] = box{718 + 74*i, 497, 68, 36}
	}
	return d
}

func (d *dashboard) maximum() {
	d.full = true
	d.values = [3]int{100, max(64, d.mem.LimitMiB()), 100}
	for i := range d.enabled {
		d.enabled[i] = d.available(i)
	}
	if d.netOn {
		d.plan.Mbps = 100000
	}
}

func (d *dashboard) busy() bool { return d.run != nil || d.pending != nil }

func (d *dashboard) canChangeGPU() bool {
	return len(d.cards) > 1 && !d.showTemps && !d.review && !d.busy()
}

func (d *dashboard) card() gpu.Adapter {
	if len(d.cards) == 0 {
		return gpu.Adapter{Name: "未检测到可用硬件显卡"}
	}
	return d.cards[d.selected]
}

func (d *dashboard) available(i int) bool {
	return i == 0 || i == 1 && d.mem.LimitMiB() >= 64 || i == 2 && len(d.cards) > 0
}

func (d *dashboard) selectedAll() bool {
	for i, on := range d.enabled {
		if d.available(i) && !on {
			return false
		}
	}
	return true
}
