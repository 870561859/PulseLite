package ui

import (
	"time"

	"pulselite/internal/hardware"
	"pulselite/internal/settings"
	"pulselite/internal/stress"
)

type reading struct {
	temps                     temperatures
	phase                     string
	working                   int32
	at                        time.Time
	loads                     [3]float64
	dispatch                  float64
	checked, written, touched uint64
	tx, rx                    float64
}

func (d *dashboard) sample(s hardware.Sample) {
	snap := d.snapshot()
	if d.run != nil && d.activeStart.IsZero() {
		if active := snap.ActiveAt; !active.IsZero() {
			d.activeStart = active
			d.lastGPU = active
			d.previous = traffic{at: active}
		}
	}
	d.mem = s.Mem
	if !d.busy() && d.full {
		d.values[1] = max(64, d.mem.LimitMiB())
	}
	r := reading{at: s.At, loads: [3]float64{s.CPU, -1, -1}, dispatch: -1, tx: -1, rx: -1}
	r.temps = temperatures{s.Temperatures.CPU, s.Temperatures.Zone, 0}
	if id := d.card().ID; id != "" && id == s.Temperatures.AdapterID {
		r.temps[2] = s.Temperatures.GPU
	}
	d.sampleNetwork(&r, snap, s.NIC)
	if s.Mem.Total > 0 {
		r.loads[1] = 100 * (1 - float64(s.Mem.Available)/float64(s.Mem.Total))
	}
	if load, ok := s.GPU[d.card().ID]; ok {
		r.loads[2] = load
	}
	if d.run != nil && s.At.After(d.start) {
		active := !d.activeStart.IsZero() && !s.At.Before(d.activeStart)
		r.phase = "内存填充"
		if active {
			r.phase = "压测"
			if d.enabled[0] {
				r.working = snap.Working
			}
		} else if d.netRun && snap.Written >= uint64(d.target)*settings.MiB {
			r.phase = "等待对端"
		}
		d.tempPeaks.include(r.temps)
		for i, v := range r.loads {
			d.peaks[i] = max(d.peaks[i], v)
		}
		if active && d.enabled[2] {
			count := snap.Dispatch
			if dt := s.At.Sub(d.lastGPU).Seconds(); dt > 0.15 {
				r.dispatch = float64(count-d.lastCount) / dt
				d.lastGPU = s.At
				d.lastCount = count
			}
		}
		r.checked = snap.Checked
		r.written = snap.Written
		r.touched = snap.Touched
		d.record = append(d.record, r)
	}
	d.live = append(d.live, r)
	if len(d.live) > 61 {
		d.live = d.live[1:]
	}
}

type traffic struct {
	at     time.Time
	tx, rx uint64
}

func (t *traffic) update(r *reading, tx, rx uint64) {
	if dt := r.at.Sub(t.at).Seconds(); !t.at.IsZero() && dt > 0.05 && tx >= t.tx && rx >= t.rx {
		r.tx = float64(tx-t.tx) / 125000 / dt
		r.rx = float64(rx-t.rx) / 125000 / dt
	}
	*t = traffic{r.at, tx, rx}
}

func (d *dashboard) sampleNetwork(r *reading, snap stress.Snapshot, sample *hardware.NetworkCounts) {
	if d.run != nil && d.netRun {
		if !d.activeStart.IsZero() && r.at.After(d.activeStart) {
			d.previous.update(r, snap.Sent, snap.Received)
		}
		return
	}
	if sample != nil && sample.Index == d.plan.Local.Index {
		d.meter.update(r, sample.TX, sample.RX)
	}
}
