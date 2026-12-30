package ui

func (d *dashboard) drawEditor(c *canvas) {
	e := d.input
	c.card(box{694, 94, 340, 590})
	title := map[int]string{custom: "自定义时长", ramEdit: "内存容量", netEdit: "网卡配对"}[e.kind]
	c.txt(717, 105, 266, 40, title, 19, 600, primary, 0)
	button := func(id int, text string, active bool) {
		b := controls[id]
		fill, color := uintptr(edge), uintptr(primary)
		if active {
			fill, color = 0x193f38, mint
		}
		if d.hover == id {
			fill = track
		}
		if id == apply {
			fill, color = mint, ink
		}
		c.fill(b, 8, fill)
		c.txt(b.x, b.y, b.w, b.h, text, 14, 600, color, 1)
	}
	input := func(id int, value string) {
		b := controls[id]
		border := uintptr(edge)
		if e.focus == id {
			border = mint
		}
		c.fill(b, 8, border)
		fill := uintptr(bg)
		if e.focus == id && e.overwrite {
			fill = 0x203e46
		}
		c.fill(box{b.x + 1, b.y + 1, b.w - 2, b.h - 2}, 7, fill)
		if e.focus == id && !e.overwrite {
			value += "|"
		}
		c.txt(b.x+13, b.y, b.w-23, b.h, value, 18, 500, primary, 0)
	}
	text := func(y int, s string) { c.txt(718, y, 297, 28, s, 14, 400, secondary, 0) }
	var opts []string
	if e.kind == netEdit {
		button(waitSide, "等待端", e.net.Host)
		button(joinSide, "连接端", !e.net.Host)
		c.fill(controls[nextNIC], 8, d.hot(nextNIC, edge))
		n := e.net.Local
		name, addr := n.Name, n.Addr.Addr().String()
		if n.Index == 0 {
			name = "没有可用的私有 IPv4 网卡"
			addr = "连接局域网后重新打开"
		}
		c.txt(729, 211, 227, 26, name, 14, 500, primary, 0)
		c.txt(729, 236, 227, 26, addr, 14, 400, dim, 0)
		if len(d.devices) > 1 {
			c.txt(944, 213, 58, 50, "切换", 14, 600, mint, 1)
		}
		if e.net.Host {
			text(295, "1. 保存后点击「开始压测」。")
			text(330, "2. 在另一台电脑选择「连接端」。")
			text(365, "3. 输入本机 IP 和新生成的配对码。")
			text(400, "双方填充内存后同时开始计时。")
		} else {
			text(275, "等待端 IPv4 地址")
			input(field, e.first)
			text(359, "8 位配对码")
			input(pin, e.second)
		}
		text(440, "双向速率上限  ·  每个方向")
		opts = []string{"100M", "1G", "10G", "满速"}
		text(521, "双方取较低速率和较短时长。")
		text(550, "仅在获授权的局域网内运行。")
	} else {
		if e.kind == custom {
			text(168, "支持 1 秒到 24 小时。")
			text(200, "输入秒数、分:秒 或 时:分:秒。")
			text(232, "也可以输入 90s、30m 或 1h30m。")
			text(274, "测试时长")
			opts = []string{"10 分", "30 分", "1 小时", "24 小时"}
		} else {
			text(166, "可分配上限   "+capacity(d.mem.LimitMiB()))
			text(199, "默认单位 GiB，支持 512M、128G、1T。")
			text(232, "步进 64 MiB，最大 1 TiB。")
			text(274, "目标容量")
			opts = []string{"16 GiB", "128 GiB", "512 GiB", "最大"}
		}
		input(field, e.first)
		text(370, "直接键入替换，按 Enter 确认。")
		text(437, "快捷选择")
	}
	for i, opt := range opts {
		button(choice+i, opt, e.kind == netEdit && e.net.Mbps == networkRates[i])
	}
	button(back, "取消", false)
	saveText := "确定"
	if e.kind == netEdit {
		saveText = "启用网卡压测"
	}
	button(apply, saveText, true)
}
