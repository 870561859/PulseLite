package ui

import (
	"fmt"
	"math"

	"pulselite/internal/hardware"
)

// Keep the same row positions as the CPU, memory and GPU load charts.
type temperatures [3]hardware.Celsius

var thermalLabels = [...]string{"CPU", "系统热区", "GPU"}

func (t *temperatures) include(sample temperatures) {
	for i, v := range sample {
		t[i] = max(t[i], v)
	}
}

func (d *dashboard) temperaturePeaks() temperatures {
	if d.run != nil || d.review {
		return d.tempPeaks
	}
	var peaks temperatures
	for _, r := range d.live {
		peaks.include(r.temps)
	}
	return peaks
}

func (d *dashboard) temperatureAtCursor() temperatures {
	if i := d.cursorIndex(); i >= 0 {
		return d.rows()[i].temps
	}
	return temperatures{}
}

func temperatureText(v hardware.Celsius) string {
	if v == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f°C", v.Degrees())
}

func (d *dashboard) temperatureBar(c *canvas, peaks temperatures) {
	values := d.temperatureAtCursor()
	scope := "近期最高 "
	if d.run != nil || d.review {
		scope = "本轮最高 "
	}
	for i, name := range thermalLabels {
		x := 374 + i*140
		color, detail := uintptr(dim), "暂无读数"
		if values[i] != 0 {
			color = accents[i]
		}
		if peaks[i] != 0 {
			detail = scope + temperatureText(peaks[i])
		}
		c.fill(box{x - 12, 22, 1, 34}, 0, edge)
		c.txt(x, 13, 126, 26, name+"  "+temperatureText(values[i]), 14, 600, color, 0)
		c.txt(x, 38, 126, 22, detail, 12, 400, dim, 0)
	}
}

func (d *dashboard) temperatureChart(c *canvas, i, y int, peak hardware.Celsius) {
	color := accents[i]
	c.card(box{26, y, 648, 112})
	if i == 1 {
		c.fill(box{45, y + 8, 30, 30}, 8, 0x192f49)
		c.dot(60, y+29, 4, color)
		c.fill(box{58, y + 14, 4, 16}, 2, color)
		c.line(color, 1.4, pt(64, y+17), pt(68, y+17))
		c.line(color, 1.4, pt(64, y+21), pt(67, y+21))
	} else {
		c.icon(i, 45, y+8)
	}
	title := thermalLabels[i]
	if i != 1 {
		title += " 温度"
	}
	info := [...]string{"CPU 传感器最高值", "ACPI 热区最高值", "所选显卡驱动读数"}[i]
	if peak == 0 {
		info = [...]string{"请运行 LibreHardwareMonitor 并启用 CPU 传感器", "系统未提供有效热区读数", "当前显卡或驱动未提供温度"}[i]
		if i == 2 && len(d.cards) == 0 {
			info = "未检测到可用硬件显卡"
		}
	}
	c.txt(85, y+7, 100, 32, title, 16, 600, primary, 0)
	c.txt(184, y+8, 425, 30, info, 13, 400, secondary, 0)
	c.txt(610, y+8, 42, 30, "°C", 13, 500, dim, 2)
	rows, idx := d.rows(), d.cursorIndex()
	var current hardware.Celsius
	if idx >= 0 {
		current = rows[idx].temps[i]
	}
	c.txt(45, y+39, 165, 40, temperatureText(current), 27, 700, color, 0)
	c.txt(47, y+78, 164, 24, "最高   "+temperatureText(peak), 13, 400, secondary, 0)
	series := make([]float64, len(rows))
	ceiling := 100.0
	for j, r := range rows {
		if v := r.temps[i]; v > 0 {
			series[j] = v.Degrees()
			ceiling = max(ceiling, math.Ceil(series[j]/20)*20)
		} else {
			series[j] = -1
		}
	}
	d.plot(c, y, color, series, ceiling, idx)
}
