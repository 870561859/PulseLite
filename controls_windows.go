package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const amber = 0xffb569
const (
	back = 30 + iota
	apply
	field
	pin
	waitSide
	joinSide
	nextNIC
	choice
)

type editor struct {
	kind, focus   int
	overwrite     bool
	first, second string
	net           plan
}

var controls = map[int]box{
	back: {715, 608, 104, 46}, apply: {831, 608, 180, 46},
	field: {717, 305, 292, 43}, pin: {717, 390, 292, 43},
	waitSide: {717, 157, 142, 37}, joinSide: {868, 157, 141, 37},
	nextNIC: {717, 209, 292, 57},
	choice:  {717, 474, 68, 36}, choice + 1: {792, 474, 68, 36}, choice + 2: {867, 474, 68, 36}, choice + 3: {942, 474, 68, 36},
}
var networkRates = []int{100, 1000, 10000, 100000}

func (d *dashboard) openEditor(id int) {
	e := editor{kind: id, focus: field, overwrite: true, net: d.plan}
	switch id {
	case custom:
		e.first = clockText(d.seconds)
	case ramEdit:
		e.first = fmt.Sprintf("%g", float64(d.values[1])/1024)
	default:
		e.kind = netEdit
		e.first = d.plan.remote
		d.devices = interfaces()
		found := false
		for _, n := range d.devices {
			if n == e.net.local {
				found = true
			}
		}
		if !found {
			e.net.local = nic{}
			if len(d.devices) > 0 {
				e.net.local = d.devices[0]
			}
		}
	}
	d.input = e
}
func (e *editor) hit(x, y int) int {
	for k, b := range controls {
		if !b.has(x, y) {
			continue
		}
		if e.kind != netEdit && k >= pin && k < choice {
			continue
		}
		if e.kind == netEdit && e.net.host && (k == field || k == pin) {
			continue
		}
		return k
	}
	return 0
}
func (d *dashboard) editClick(id int) {
	e := &d.input
	switch id {
	case back:
		*e = editor{}
	case apply:
		switch e.kind {
		case custom:
			n, err := parseTime(e.first)
			if err != nil {
				message("自定义时长", err.Error(), true)
				return
			}
			d.duration = -1
			d.seconds = n
		case ramEdit:
			d.mem = ramInfo()
			n, err := parseRAM(e.first)
			if err != nil {
				message("内存容量", err.Error(), true)
				return
			}
			if n > d.mem.limit() {
				message("内存容量", "本机当前可分配上限为 "+capacity(d.mem.limit())+"，已预留系统空间。", true)
				return
			}
			d.full = false
			d.values[1] = n
			d.enabled[1] = true
		case netEdit:
			e.net.seconds = d.seconds
			e.net.remote = e.first
			e.net.code = e.second
			if e.net.host {
				e.net.code = "00000000"
			}
			if err := e.net.validate(); err != nil {
				message("网卡配对", err.Error(), true)
				return
			}
			if e.net.local != d.plan.local {
				d.live = nil
				d.meter = traffic{}
			}
			d.plan = e.net
			monitoredNIC.Store(uint32(d.plan.local.index))
			d.netOn = true
		}
		*e = editor{}
	case field, pin:
		e.focus = id
		e.overwrite = true
	case waitSide, joinSide:
		e.net.host = id == waitSide
		e.overwrite = true
		e.focus = field
	case nextNIC:
		for i, n := range d.devices {
			if e.net.local == n {
				e.net.local = d.devices[(i+1)%len(d.devices)]
				break
			}
		}
	case choice, choice + 1, choice + 2, choice + 3:
		i := id - choice
		switch e.kind {
		case custom:
			e.first = []string{"10m", "30m", "1h", "24h"}[i]
		case ramEdit:
			if i == 3 {
				d.mem = ramInfo()
				if d.mem.limit() < 64 {
					message("内存容量", "剩余内存不足", true)
					return
				}
				d.full = true
				d.values[1] = d.mem.limit()
				d.enabled[1] = true
				*e = editor{}
				return
			}
			e.first = []string{"16", "128", "512"}[i]
		default:
			e.net.mbps = networkRates[i]
		}
		e.overwrite = true
	}
}
func (d *dashboard) typeChar(r rune) {
	e := &d.input
	if e.kind == 0 {
		return
	}
	switch r {
	case 13:
		d.editClick(apply)
		return
	case 9:
		if e.focus == field {
			e.focus = pin
		} else {
			e.focus = field
		}
		if e.kind != netEdit {
			e.focus = field
		}
		e.overwrite = true
		return
	case 1:
		e.overwrite = true
		return
	}
	if e.kind == netEdit && e.net.host {
		return
	}
	s := &e.first
	if e.focus == pin {
		s = &e.second
	}
	if r == 8 {
		if e.overwrite {
			*s = ""
		} else if len(*s) > 0 {
			*s = (*s)[:len(*s)-1]
		}
		e.overwrite = false
		return
	}
	if r < '0' || r > '9' {
		if e.focus == pin || !strings.ContainsRune(".:hHmMsStTgGiIbB", r) {
			return
		}
	}
	if e.overwrite {
		*s = ""
		e.overwrite = false
	}
	if len(*s) < 20 {
		*s += string(r)
	}
}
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
		button(waitSide, "等待端", e.net.host)
		button(joinSide, "连接端", !e.net.host)
		c.fill(controls[nextNIC], 8, d.hot(nextNIC, edge))
		n := e.net.local
		name, addr := n.name, n.addr.Addr().String()
		if n.index == 0 {
			name = "没有可用的私有 IPv4 网卡"
			addr = "连接局域网后重新打开"
		}
		c.txt(729, 211, 227, 26, name, 14, 500, primary, 0)
		c.txt(729, 236, 227, 26, addr, 14, 400, dim, 0)
		if len(d.devices) > 1 {
			c.txt(944, 213, 58, 50, "切换", 14, 600, mint, 1)
		}
		if e.net.host {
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
			text(166, "可分配上限   "+capacity(d.mem.limit()))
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
		button(choice+i, opt, e.kind == netEdit && e.net.mbps == networkRates[i])
	}
	button(back, "取消", false)
	saveText := "确定"
	if e.kind == netEdit {
		saveText = "启用网卡压测"
	}
	button(apply, saveText, true)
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
		if d.plan.host {
			label = "等待端"
		}
		rate := d.plan.mbps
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
func (d *dashboard) sampleNetwork(r *reading) {
	if d.run != nil && d.netRun {
		if !d.activeStart.IsZero() && r.at.After(d.activeStart) {
			d.previous.update(r, d.run.sent.Load(), d.run.received.Load())
		}
		return
	}
	if sample := latestNIC.Load(); sample != nil && sample.index == d.plan.local.index {
		d.meter.update(r, sample.tx, sample.rx)
	}
}

func (d *dashboard) networkChart(c *canvas) {
	const y = 491
	c.card(box{26, y, 648, 112})
	c.icon(3, 45, y+8)
	c.txt(85, y+7, 62, 32, "网卡", 17, 600, primary, 0)
	n := d.plan.local
	if d.review {
		n = d.resultNIC
	}
	model := n.name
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
