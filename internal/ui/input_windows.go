package ui

import (
	"math"

	"pulselite/internal/hardware"
)

func (d *dashboard) hit(x, y int) int {
	if d.input.kind != 0 {
		return d.input.hit(x, y)
	}
	for id, r := range regions {
		if !r.has(x, y) {
			continue
		}
		if id == graph {
			if (y-128)%121 < 45 || (y-128)%121 > 113 {
				continue
			}
			return id
		}
		if id == action || id == switchChart || id == help && !d.busy() {
			return id
		}
		if d.busy() {
			continue
		}
		if id == change && !d.canChangeGPU() {
			continue
		}
		if (id == save || id == history) && len(d.record) == 0 {
			continue
		}
		if id >= toggle && id < length && !d.available((id-toggle)%3) && !(id == toggle+1 && d.enabled[1]) {
			continue
		}
		return id
	}
	return none
}

func (d *dashboard) slide(i, x int) {
	fraction := max(0.0, min(1.0, float64(x-724)/278))
	if i == 1 {
		d.full = fraction >= 1
		d.values[i] = 64 + 64*int(math.Round(fraction*float64(max(0, d.mem.LimitMiB()/64-1))))
	} else {
		d.values[i] = 10 + 5*int(math.Round(fraction*18))
	}
	d.enabled[i] = true
}

func (d *dashboard) click(id, x int) {
	if d.input.kind != 0 {
		d.editClick(id)
		return
	}
	switch {
	case id == switchChart:
		d.showTemps = !d.showTemps
	case id == action:
		if d.busy() {
			d.cancel()
		} else {
			d.begin()
		}
	case id == help:
		message("使用说明", "先填满所选内存，再启动其余负载并开始倒计时。填充后内存继续校验。CPU、GPU 设为 100%，内存自动取安全上限，点击容量可精确输入。点击自定义输入时长。\n\n网卡需两台电脑。先在一台选择等待端并开始，另一台选择连接端，输入对方 IP 和配对码后开始。双向传输，按双方较短时长和较低限速执行。仅在获准的隔离局域网使用。\n\n按 Esc 停止。程序没有过热自动停止功能。温度曲线可在压测中切换。CPU 取已运行的 LibreHardwareMonitor 或 Open Hardware Monitor 提供的最高 CPU 温度，GPU 使用所选显卡的驱动读数。系统热区由固件提供，不能当作 CPU 核温。破折号表示暂无读数。\n\n图表显示系统负载，GPU 计数器不可用时显示计算批次/秒。", false)
	case d.busy():
		return
	case id == fullLoad:
		d.mem = hardware.ReadMemory()
		d.maximum()
	case id == networkToggle && d.netOn:
		d.netOn = false
	case id == networkToggle || id == netEdit || id == custom || id == ramEdit:
		d.openEditor(id)
	case id == history:
		d.review = !d.review
	case id == change:
		d.selected = (d.selected + 1) % len(d.cards)
		d.monitor.SelectGPU(d.card().ID)
		d.live = nil
	case id == save:
		exportCSV(d.record)
	case id == all:
		on := !d.selectedAll()
		if !on {
			d.netOn = false
		}
		for i := range d.enabled {
			d.enabled[i] = on && d.available(i)
		}
	case id >= toggle && id < slider:
		i := id - toggle
		d.enabled[i] = !d.enabled[i]
	case id >= slider && id < length:
		d.drag = id
		d.slide(id-slider, x)
	case id >= length && id < action:
		d.duration = id - length
		d.seconds = lengths[d.duration]
	}
}
