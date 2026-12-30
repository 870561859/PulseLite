package ui

func (d *dashboard) paint(c *canvas) {
	c.fill(box{0, 0, 1060, 708}, 0, bg)
	c.fill(box{26, 20, 38, 38}, 11, mint)
	c.line(ink, 2.8, pt(31, 39), pt(38, 39), pt(43, 28), pt(48, 50), pt(53, 39), pt(59, 39))
	c.txt(76, 17, 140, 42, "PulseLite", 25, 700, primary, 0)
	c.fill(box{212, 28, 1, 22}, 0, track)
	c.txt(230, 19, 240, 40, "硬件冒烟测试", 16, 500, secondary, 0)
	peaks := d.temperaturePeaks()
	d.temperatureBar(c, peaks)
	c.dot(808, 39, 7, 0x12332e)
	c.dot(808, 39, 3, mint)
	mode, title := "实时监测", "实时负载"
	if d.review {
		mode, title = "结果回看", "本次负载"
	}
	c.txt(823, 20, 90, 38, mode, 14, 500, mint, 0)
	switchLabel := "温度曲线"
	if d.showTemps {
		title = "实时温度"
		if d.review {
			title = "本次温度"
		}
		switchLabel = "负载曲线"
	}
	c.fill(regions[switchChart], 8, d.hot(switchChart, panel))
	c.txt(134, 87, 100, 32, switchLabel, 14, 500, mint, 1)
	if d.busy() {
		c.txt(910, 20, 125, 38, "Esc 停止", 14, 500, secondary, 1)
	} else {
		c.fill(regions[help], 9, d.hot(help, panel))
		c.dot(941, 38, 9, secondary)
		c.dot(941, 38, 7, d.hot(help, panel))
		c.txt(933, 28, 16, 20, "?", 13, 700, secondary, 1)
		c.txt(958, 20, 70, 36, "使用说明", 14, 500, primary, 0)
	}
	c.fill(box{26, 76, 1008, 1}, 0, edge)
	c.txt(26, 86, 108, 34, title, 19, 600, primary, 0)
	hint := "最近 60 秒   /   每秒采样"
	if !d.busy() && len(d.record) > 0 {
		button := "回看压测"
		if d.review {
			button = "返回实时"
			hint = d.start.Format("15:04:05") + "  —  " + d.end.Format("15:04:05")
		}
		c.fill(regions[history], 8, d.hot(history, panel))
		c.txt(244, 87, 100, 32, button, 14, 500, mint, 1)
	}
	if d.inspecting() {
		idx := d.cursorIndex()
		if idx >= 0 {
			hint = d.rows()[idx].at.Format("15:04:05") + "   ·   历史采样"
		}
	}
	c.txt(351, 86, 323, 34, hint, 13, 400, dim, 2)
	snap := d.snapshot()
	for i := 0; i < 3; i++ {
		if d.showTemps {
			d.temperatureChart(c, i, 128+121*i, peaks[i])
		} else {
			d.chart(c, i, 128+121*i, snap)
		}
	}
	d.networkChart(c)
	if d.input.kind != 0 {
		d.drawEditor(c)
	} else {
		d.settings(c)
	}
	d.summary(c, snap)
}

func (d *dashboard) hot(id int, color uintptr) uintptr {
	if d.hover == id {
		return track
	}
	return color
}
