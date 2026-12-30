package hardware

import (
	"context"
	"runtime"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
)

type Sample struct {
	At           time.Time
	CPU          float64
	Mem          Memory
	GPU          map[string]float64
	NIC          *NetworkCounts
	Temperatures Temperatures
}

type NetworkCounts struct {
	Index  int
	TX, RX uint64
}

type Monitor struct {
	nic atomic.Uint32
	gpu atomic.Pointer[string]
}

func (m *Monitor) SelectGPU(id string) { m.gpu.Store(&id) }
func (m *Monitor) gpuID() string {
	if id := m.gpu.Load(); id != nil {
		return *id
	}
	return ""
}

func (m *Monitor) SelectNIC(index int) { m.nic.Store(uint32(index)) }

func (m *Monitor) sampleNIC() *NetworkCounts {
	idx := m.nic.Load()
	if idx == 0 {
		return nil
	}
	row := windows.MibIfRow2{InterfaceIndex: idx}
	if windows.GetIfEntry2Ex(0, &row) != nil {
		return nil
	}
	return &NetworkCounts{int(idx), row.OutOctets, row.InOctets}
}

func (m *Monitor) Run(ctx context.Context, out chan<- Sample) {
	runtime.LockOSThread()
	// Keep the thread locked through return so group affinity cannot leak to another goroutine.
	var temps thermometers
	temps.start(ctx, m)
	groups := Groups()
	var t CPUTimes
	var meter gpuMeter
	t.Read(groups)
	meter.open()
	defer func() {
		if meter.query != 0 {
			closeQuery.Call(meter.query)
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
		x := Sample{At: time.Now(), CPU: t.Read(groups), Mem: ReadMemory(), GPU: meter.read(), NIC: m.sampleNIC()}
		x.Temperatures = temps.sample(x.At, m.gpuID())
		select {
		case out <- x:
		default:
		}
	}
}
