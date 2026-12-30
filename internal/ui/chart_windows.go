package ui

import (
	"fmt"
	"math"

	"pulselite/internal/settings"
	"pulselite/internal/stress"
)

func (d *dashboard) rows() []reading {
	if d.review {
		return d.record
	}
	return d.live
}

func (d *dashboard) span() int {
	if d.review {
		return max(1, len(d.record)-1)
	}
	return 60
}

func (d *dashboard) offset() int {
	return max(0, min(d.span(), int(math.Round(float64(615-d.cursorX)*float64(d.span())/400))))
}

func (d *dashboard) inspecting() bool { return d.hover == graph && d.offset() < len(d.rows()) }
func (d *dashboard) cursorIndex() int {
	last := len(d.rows()) - 1
	if !d.inspecting() {
		return last
	}
	return last - d.offset()
}

func (d *dashboard) chart(c *canvas, i, y int, snap stress.Snapshot) {
	c.card(box{26, y, 648, 112})
	color := accents[i]
	c.icon(i, 45, y+8)
	c.txt(85, y+7, 62, 32, []string{"CPU", "内存", "GPU"}[i], 17, 600, primary, 0)
	rows, idx := d.rows(), d.cursorIndex()
	model, detail := d.cpu, fmt.Sprintf("%d 组 · %d 线程", d.groups, d.threads)
	if d.run != nil && d.enabled[0] {
		detail = fmt.Sprintf("已绑定 %d/%d", snap.Bound, d.threads)
		if snap.ActiveAt.IsZero() {
			detail = "等待内存就绪"
			if d.target == 0 {
				detail = "等待启动"
			}
		}
	} else if d.review && d.bound > 0 {
		detail = fmt.Sprintf("已绑定 %d/%d", d.bound, d.threads)
	}
	switch i {
	case 1:
		model = "物理内存"
		if d.mem.Total > 0 {
			total := float64(d.mem.Total) / (1 << 30)
			used := float64(d.mem.Total-d.mem.Available) / (1 << 30)
			if idx >= 0 && rows[idx].loads[1] >= 0 {
				used = total * rows[idx].loads[1] / 100
			}
			detail = fmt.Sprintf("%.1f / %.1f GB", used, total)
		} else {
			detail = "不可用"
		}
	case 2:
		a := d.card()
		if d.review && len(d.cards) > 0 {
			a = d.cards[d.testedCard]
		}
		model = a.Name
		detail = ""
		if a.VRAM >= settings.MiB {
			detail = fmt.Sprintf("%.1f GB 显存", float64(a.VRAM)/(1<<30))
		}
		if len(d.cards) > 1 && !d.review && !d.busy() {
			detail = ""
			b := regions[change]
			c.fill(b, 8, d.hot(change, edge))
			c.txt(b.x, b.y, b.w, b.h, fmt.Sprintf("切换 %d/%d", d.selected+1, len(d.cards)), 13, 500, secondary, 1)
		}
	}
	c.txt(144, y+8, 355, 30, model, 14, 400, secondary, 0)
	c.txt(500, y+8, 154, 30, detail, 13, 400, secondary, 2)
	rate := false
	if i == 2 && len(rows) > 0 && rows[len(rows)-1].loads[2] < 0 {
		for _, row := range rows {
			if row.dispatch >= 0 {
				rate = true
				break
			}
		}
	}
	value, peak, ceiling := -1.0, -1.0, 100.0
	suffix := "%"
	series := make([]float64, 0, len(rows))
	for j, row := range rows {
		v := row.loads[i]
		if rate {
			v = row.dispatch
		}
		series = append(series, v)
		if j == idx {
			value = v
		}
		peak = max(peak, v)
	}
	if rate {
		ceiling = max(10, math.Ceil(peak/10)*10)
		suffix = " 次/秒"
	}
	big := metric(value, "%")
	small := "峰值   " + metric(peak, suffix)
	if i == 0 && d.run != nil && d.enabled[0] && !snap.ActiveAt.IsZero() {
		small = fmt.Sprintf("活跃线程 %d/%d", snap.Working, d.threads)
	} else if i == 0 && d.review && d.bound > 0 && idx >= 0 && rows[idx].phase == "压测" {
		small = fmt.Sprintf("活跃线程 %d/%d", rows[idx].working, d.threads)
	}
	size := 31
	if rate {
		big = metric(value, "")
		small = "计算批次 / 秒"
		size = 30
	}
	if value < 0 && peak < 0 {
		small = "等待采样"
		if i == 2 && len(rows) > 1 {
			small = "利用率不可用"
			if len(d.cards) == 0 {
				small = "已跳过 GPU 测试"
			}
		}
	}
	c.txt(45, y+39, 160, 40, big, size, 700, color, 0)
	c.txt(47, y+78, 158, 24, small, 13, 400, secondary, 0)
	d.plot(c, y, color, series, ceiling, idx)
}

// Negative points break the line when a sensor has no reading.
func (d *dashboard) plot(c *canvas, y int, color uintptr, series []float64, ceiling float64, idx int) {
	top, bottom := y+46, y+98
	for j := 0; j <= 4; j++ {
		sy := top + 13*j
		c.line(0x253040, 1, pt(215, sy), pt(615, sy))
		if j%2 == 0 {
			c.txt(619, sy-10, 40, 20, fmt.Sprintf("%.0f", ceiling*float64(4-j)/4), 11, 400, dim, 2)
		}
	}
	for j := 0; j <= 6; j++ {
		x := 215 + j*400/6
		c.line(0x202c3b, 1, pt(x, top), pt(x, bottom))
	}
	var points []point
	flush := func() { c.area(color, points, top, bottom); c.line(color, 2.3, points...); points = nil }
	for j, v := range series {
		if v < 0 {
			flush()
			continue
		}
		x := 615 - int(math.Round(float64(len(series)-1-j)*400/float64(d.span())))
		h := bottom - int(math.Round(v*52/ceiling))
		points = appendPoint(points, pt(x, h))
		if j == idx {
			if d.inspecting() {
				c.line(dim, 1, pt(x, top), pt(x, bottom))
			}
			c.dot(x, h, 5, panel)
			c.dot(x, h, 3, color)
		}
	}
	flush()
}

func (d *dashboard) networkChart(c *canvas) {
	const y = 491
	c.card(box{26, y, 648, 112})
	c.icon(3, 45, y+8)
	c.txt(85, y+7, 62, 32, "网卡", 17, 600, primary, 0)
	n := d.plan.Local
	if d.review {
		n = d.resultNIC
	}
	model := n.Name
	if model == "" {
		model = "未连接局域网"
	}
	if d.netRun && (d.run != nil || d.review) {
		model += "  ·  双向压测流量"
	}
	c.txt(144, y+8, 350, 30, model, 14, 400, secondary, 0)
	c.txt(490, y+8, 163, 30, "Mbps", 13, 500, secondary, 2)
	rows, idx := d.rows(), d.cursorIndex()
	ceiling := 1.0
	for _, r := range rows {
		ceiling = max(ceiling, r.tx, r.rx)
	}
	ceiling = math.Ceil(ceiling)
	for j := 0; j <= 4; j++ {
		sy := y + 46 + 13*j
		c.line(0x253040, 1, pt(215, sy), pt(615, sy))
		if j%2 == 0 {
			c.txt(616, sy-10, 47, 20, fmt.Sprintf("%g", ceiling*float64(4-j)/4), 11, 400, dim, 2)
		}
	}
	for j := 0; j <= 6; j++ {
		x := 215 + j*400/6
		c.line(0x202c3b, 1, pt(x, y+46), pt(x, y+98))
	}
	for k, color := range []uintptr{amber, blue} {
		var points []point
		value := "—"
		for j, r := range rows {
			v := r.tx
			if k == 1 {
				v = r.rx
			}
			if v < 0 {
				c.line(color, 2, points...)
				points = nil
				continue
			}
			x := 615 - int(math.Round(float64(len(rows)-1-j)*400/float64(d.span())))
			h := y + 98 - int(math.Round(v*52/ceiling))
			points = appendPoint(points, pt(x, h))
			if j == idx {
				value = fmt.Sprintf("%.1f", v)
				if d.inspecting() {
					c.line(dim, 1, pt(x, y+46), pt(x, y+98))
				}
				c.dot(x, h, 3, color)
			}
		}
		c.line(color, 2, points...)
		c.txt(46, y+42+k*29, 45, 30, []string{"发送", "接收"}[k], 14, 500, color, 0)
		c.txt(88, y+42+k*29, 120, 30, value, 20, 700, color, 0)
	}
}
