package ui

import (
	"context"
	"time"

	"pulselite/internal/hardware"
	"pulselite/internal/network"
	"pulselite/internal/settings"
	"pulselite/internal/stress"
)

type connected struct {
	pair *network.Link
	err  error
}

func (d *dashboard) begin() {
	if !d.netOn {
		d.startRun(nil)
		return
	}
	p := d.plan
	p.Seconds = d.seconds
	if p.Host {
		code, err := network.PairingCode()
		if err != nil {
			message("网卡压测", err.Error(), true)
			return
		}
		p.Code = code
	}
	if err := p.Validate(); err != nil {
		message("网卡压测", err.Error(), true)
		return
	}
	d.plan = p
	d.review = false
	d.stopping = false
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	d.abort = stop
	ch := make(chan connected, 1)
	d.pending = ch
	go func() {
		pair, err := p.Connect(ctx)
		if ctx.Err() != nil {
			if pair != nil {
				pair.Close()
			}
			ch <- connected{nil, ctx.Err()}
			return
		}
		ch <- connected{pair, err}
	}()
}

func (d *dashboard) startRun(pair *network.Link) {
	d.mem = hardware.ReadMemory()
	if d.full {
		d.values[1] = max(64, d.mem.LimitMiB())
	}
	var v [3]int
	for i, on := range d.enabled {
		if on {
			v[i] = d.values[i]
		}
	}
	if v == [3]int{} && pair == nil {
		return
	}
	if v[1] > d.mem.LimitMiB() {
		if pair != nil {
			pair.Close()
		}
		message("内存分配", "当前内存不足，可分配上限为 "+capacity(d.mem.LimitMiB())+"。请调低或选择最大值。", true)
		return
	}
	d.runSeconds = d.seconds
	d.netRun = pair != nil
	if pair != nil {
		d.runSeconds = pair.Seconds
		d.runRate = pair.Mbps
	}
	d.resultNIC = d.plan.Local
	d.review = false
	d.testedCard = d.selected
	d.ramLimit = d.mem.LimitMiB()
	d.target = v[1]
	d.covered, d.firstWrite, d.checked = 0, 0, 0
	d.record = nil
	d.activeStart = time.Time{}
	d.peaks = [3]float64{-1, -1, -1}
	d.tempPeaks = temperatures{}
	d.stopping = false
	d.status = ""
	d.lastCount = 0
	d.run = stress.Start(stress.Plan{
		CPU: v[0], RAMMiB: v[1], GPU: v[2], Adapter: d.card(),
		Duration: time.Duration(d.runSeconds) * time.Second, Link: pair,
	})
	d.start = d.run.StartedAt()
	d.lastGPU = d.start
	d.previous = traffic{at: d.start}
}

func (d *dashboard) cancel() {
	if d.pending != nil {
		d.stopping = true
		d.abort()
	}
	if d.run != nil && !d.stopping {
		d.stopping = true
		d.run.Stop()
	}
}

func (d *dashboard) finish() bool {
	if d.pending != nil {
		select {
		case r := <-d.pending:
			d.abort()
			d.pending = nil
			if d.stopping {
				if r.pair != nil {
					r.pair.Close()
				}
				return true
			}
			if r.err != nil {
				message("网卡配对", "未配对，压测未启动。"+r.err.Error(), true)
				return true
			}
			d.startRun(r.pair)
			return true
		default:
			return false
		}
	}
	if d.run == nil {
		return false
	}
	select {
	case err := <-d.run.Done():
		snap := d.run.Snapshot()
		d.end = time.Now()
		if active := snap.ActiveAt; !active.IsZero() {
			d.activeStart = active
			if !d.stopping && err == nil {
				d.end = active.Add(time.Duration(d.runSeconds) * time.Second)
			}
		}
		d.bound = int(snap.Bound)
		d.covered = snap.Touched
		d.firstWrite = snap.Written
		d.checked = snap.Checked
		verified := snap.Verified
		gpuEmpty := d.enabled[2] && snap.Dispatch == 0
		netEmpty := d.netRun && (snap.Sent == 0 || snap.Received == 0)
		d.run = nil
		d.meter = traffic{}
		d.review = len(d.record) > 0
		d.status = "压测完成"
		if d.enabled[0] && d.bound < d.threads {
			d.status = "已结束 · 部分线程未绑定"
		}
		if verified < uint64(d.target)*settings.MiB {
			d.status = "首轮校验未完成"
		}
		if d.covered < uint64(d.target)*settings.MiB {
			d.status = "到时结束 · 内存未跑满"
		}
		if gpuEmpty {
			d.status = "到时结束 · GPU 未完成计算"
		}
		if netEmpty {
			d.status = "到时结束 · 未完成双向传输"
		}
		if d.stopping {
			d.status = "已手动停止"
		}
		if err != nil {
			d.status = "压测异常"
			message("压测已停止", err.Error(), true)
		}
		return true
	default:
		return false
	}
}
