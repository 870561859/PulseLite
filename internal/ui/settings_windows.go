package ui

import (
	"fmt"
	"math"

	"pulselite/internal/settings"
)

func (d *dashboard) settings(c *canvas) {
	c.card(box{694, 94, 340, 590})
	c.txt(718, 103, 170, 40, "压测设置", 19, 600, primary, 0)
	if !d.busy() {
		c.fill(regions[fullLoad], 8, d.hot(fullLoad, 0x18372f))
		c.txt(840, 104, 96, 36, "一键满载", 14, 600, mint, 1)
		s := "全选"
		if d.selectedAll() {
			s = "清空"
		}
		tint := uintptr(mint)
		if d.hover == all {
			tint = primary
		}
		c.txt(943, 104, 65, 36, s, 14, 500, tint, 2)
	} else {
		c.txt(895, 104, 112, 36, "参数已锁定", 13, 400, dim, 2)
	}
	c.fill(box{718, 152, 290, 1}, 0, edge)
	for i := 0; i < 3; i++ {
		y := 177 + i*72
		color := accents[i]
		on := d.enabled[i]
		enabled := d.available(i) || d.run != nil && on
		textColor := uintptr(primary)
		if !enabled {
			textColor = dim
			color = dim
		}
		if on {
			c.fill(box{718, y - 10, 20, 20}, 5, color)
			c.check(728, y, ink)
		} else {
			border := uintptr(dim)
			if d.hover == toggle+i {
				border = color
			}
			c.fill(box{718, y - 10, 20, 20}, 5, border)
			c.fill(box{720, y - 8, 16, 16}, 4, panel)
		}
		c.txt(749, y-16, 156, 32, []string{"CPU 目标", "内存读写", "GPU 目标"}[i], 16, 600, textColor, 0)
		val := d.values[i]
		label := fmt.Sprintf("%d%%", val)
		f := float64(val-10) / 90
		if i == 1 {
			label = capacity(val)
			if d.full {
				label = shortSize(uint64(val) * settings.MiB)
				label = "最大 " + label
			}
			if !d.busy() {
				label += " ›"
				c.fill(regions[ramEdit], 7, d.hot(ramEdit, edge))
			}
			limit := d.mem.LimitMiB()
			if d.run != nil {
				limit = d.ramLimit
			}
			f = min(1, float64(val-64)/float64(max(1, limit-64)))
			if d.full {
				f = 1
			}
		}
		if !enabled {
			label = "不可用"
			f = 0
		}
		c.txt(865, y-16, 139, 32, label, 14, 600, color, 2)
		y += 31
		end := 724 + int(math.Round(f*278))
		c.fill(box{724, y - 3, 278, 6}, 3, track)
		if !on {
			color = 0x526379
		}
		if enabled {
			c.fill(box{724, y - 3, end - 724, 6}, 3, color)
			if d.hover == slider+i || d.drag == slider+i {
				c.dot(end, y, 12, 0x354453)
			}
			c.dot(end, y, 8, color)
			c.dot(end, y, 4, panel)
		}
	}
	d.networkSetting(c)
	c.fill(box{718, 438, 290, 1}, 0, edge)
	customLabel := "自定义  ›"
	if d.duration < 0 {
		customLabel = clockText(d.seconds) + "  ›"
	}
	c.fill(regions[custom], 8, d.hot(custom, edge))
	c.txt(851, 452, 154, 39, customLabel, 14, 500, mint, 1)
	c.txt(718, 456, 230, 32, "测试时长", 16, 600, primary, 0)
	for i, label := range labels {
		b := regions[length+i]
		color := uintptr(secondary)
		c.fill(b, 8, d.hot(length+i, 0x202c3b))
		if i == d.duration {
			c.fill(b, 8, 0x339d84)
			c.fill(box{b.x + 1, b.y + 1, b.w - 2, b.h - 2}, 7, 0x163932)
			color = mint
		}
		c.txt(b.x, b.y, b.w, b.h, label, 14, 500, color, 1)
	}
	b := regions[action]
	button, text := "开始压测", uintptr(mint)
	if d.hover == action {
		text = 0x6af1c8
	}
	if d.enabled == [3]bool{} && !d.netOn {
		text = track
		button = "选择压测项目"
	}
	if d.busy() {
		button = "停止压测"
		text = red
		if d.stopping {
			button = "正在停止"
		}
	}
	c.fill(b, 12, text)
	if d.enabled == [3]bool{} && !d.netOn {
		c.txt(b.x, b.y, b.w, b.h, button, 17, 600, secondary, 1)
	} else {
		if !d.busy() {
			for i := 0; i <= 12; i++ {
				c.line(ink, 1.6, pt(811+i, 595+i*2/3), pt(811+i, 611-i*2/3))
			}
		} else {
			c.fill(box{810, 596, 14, 14}, 3, ink)
		}
		c.txt(832, b.y, 100, b.h, button, 18, 600, ink, 1)
	}
	hint := "到时自动停止    ·    Esc 提前停止"
	if d.enabled[1] && !d.busy() {
		hint = "先填充内存    ·    再开始计时"
	}
	c.txt(705, 640, 318, 30, hint, 13, 400, dim, 1)
}

func (d *dashboard) networkSetting(c *canvas) {
	b := box{718, 388, 20, 20}
	if d.netOn {
		c.fill(b, 5, amber)
		c.check(728, 398, ink)
	} else {
		c.fill(b, 5, dim)
		c.fill(box{720, 390, 16, 16}, 4, panel)
	}
	c.txt(749, 378, 105, 40, "网卡双向", 16, 600, primary, 0)
	label := "局域网配对  ›"
	if d.netOn {
		label = "连接端"
		if d.plan.Host {
			label = "等待端"
		}
		rate := d.plan.Mbps
		if d.run != nil {
			rate = d.runRate
		}
		if rate == 100000 {
			label += " · 满速"
		} else {
			label += fmt.Sprintf(" · %dM", rate)
		}
		if !d.busy() {
			label += " ›"
		}
	}
	c.fill(regions[netEdit], 8, d.hot(netEdit, edge))
	c.txt(854, 378, 154, 40, label, 14, 500, amber, 1)
}
