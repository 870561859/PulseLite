package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

type reading struct {
	phase                     string
	working                   int32
	at                        time.Time
	loads                     [3]float64
	dispatch                  float64
	checked, written, touched uint64
	tx, rx                    float64
}

type dashboard struct {
	activeStart                  time.Time
	peaks                        [3]float64
	cpu                          string
	groups                       []cpuGroup
	workers                      []workload
	bound                        int
	runRate                      int
	cards                        []adapter
	selected                     int
	mem                          memory
	live, record                 []reading
	enabled                      [3]bool
	values                       [3]int
	duration                     int
	run                          *session
	start, end, lastGPU          time.Time
	lastCount                    uint64
	stopping                     bool
	status                       string
	hover, drag                  int
	cursorX                      int
	review                       bool
	testedCard, ramLimit         int
	full                         bool
	seconds, runSeconds          int
	netOn                        bool
	devices                      []nic
	plan                         plan
	resultNIC                    nic
	pending                      chan connected
	abort                        context.CancelFunc
	input                        editor
	meter                        traffic
	netRun                       bool
	previous                     traffic
	covered, firstWrite, checked uint64
	target                       int
}

var lengths = []int{30, 60, 300, 900}
var labels = []string{"30 秒", "1 分钟", "5 分钟", "15 分钟"}

const (
	none     = 0
	toggle   = 1
	slider   = 4
	length   = 7
	action   = 11
	all      = 12
	help     = 13
	save     = 14
	change   = 15
	graph    = 16
	history  = 17
	custom   = 18
	ramEdit  = 19
	network  = 20
	netEdit  = 21
	fullLoad = 22
)

var regions = map[int]box{
	toggle: {718, 161, 290, 32}, toggle + 1: {718, 233, 145, 32}, toggle + 2: {718, 305, 290, 32},
	slider: {718, 193, 290, 35}, slider + 1: {718, 265, 290, 35}, slider + 2: {718, 337, 290, 35},
	action: {718, 576, 290, 54}, all: {943, 104, 67, 36}, fullLoad: {840, 104, 96, 36}, help: {918, 20, 114, 36},
	history: {134, 87, 105, 32}, save: {535, 632, 120, 36}, change: {570, 377, 87, 32}, graph: {213, 166, 404, 437},
	network: {718, 378, 135, 40}, netEdit: {854, 378, 154, 40},
	custom: {850, 452, 158, 39}, ramEdit: {865, 232, 143, 34},
}

func newDashboard() *dashboard {
	d := &dashboard{cpu: cpuName(), cards: adapters(), mem: ramInfo(), enabled: [3]bool{true, false, false}, duration: 0, cursorX: -1}
	for i, a := range d.cards {
		if a.vram > d.card().vram {
			d.selected = i
		}
	}
	d.groups = cpuGroups()
	d.workers = cpuWorkers(d.groups)
	d.seconds = 30
	d.devices = interfaces()
	d.plan = plan{host: true, mbps: 100000}
	if len(d.devices) > 0 {
		d.plan.local = d.devices[0]
		monitoredNIC.Store(uint32(d.plan.local.index))
	}
	d.maximum()
	for i := range lengths {
		regions[length+i] = box{718 + 74*i, 497, 68, 36}
	}
	return d
}
func (d *dashboard) maximum() {
	d.full = true
	d.values = [3]int{100, max(64, d.mem.limit()), 100}
	for i := range d.enabled {
		d.enabled[i] = d.available(i)
	}
	if d.netOn {
		d.plan.mbps = 100000
	}
}
func (d *dashboard) busy() bool { return d.run != nil || d.pending != nil }
func (d *dashboard) card() adapter {
	if len(d.cards) == 0 {
		return adapter{name: "未检测到可用硬件显卡"}
	}
	return d.cards[d.selected]
}
func (d *dashboard) available(i int) bool {
	return i == 0 || i == 1 && d.mem.limit() >= 64 || i == 2 && len(d.cards) > 0
}
func (d *dashboard) selectedAll() bool {
	for i, on := range d.enabled {
		if d.available(i) && !on {
			return false
		}
	}
	return true
}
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
		if id == action || id == help && !d.busy() {
			return id
		}
		if d.busy() {
			continue
		}
		if id == change && (len(d.cards) < 2 || d.review) || (id == save || id == history) && len(d.record) == 0 {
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
		d.values[i] = 64 + 64*int(math.Round(fraction*float64(max(0, d.mem.limit()/64-1))))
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
	case id == action:
		if d.busy() {
			d.cancel()
		} else {
			d.begin()
		}
	case id == help:
		message("使用说明", "先填满所选内存，再启动其余负载并开始倒计时。填充后内存继续校验。CPU、GPU 设为 100%，内存自动取安全上限，点击容量可精确输入。点击自定义输入时长。\n\n网卡需两台电脑。先在一台选择等待端并开始，另一台选择连接端，输入对方 IP 和配对码后开始。双向传输，按双方较短时长和较低限速执行。仅在获准的隔离局域网使用。\n\n按 Esc 停止。程序不监控温度，请留意散热。图表显示系统负载，GPU 计数器不可用时显示计算批次/秒。", false)
	case d.busy():
		return
	case id == fullLoad:
		d.mem = ramInfo()
		d.maximum()
	case id == network && d.netOn:
		d.netOn = false
	case id == network || id == netEdit || id == custom || id == ramEdit:
		d.openEditor(id)
	case id == history:
		d.review = !d.review
	case id == change:
		d.selected = (d.selected + 1) % len(d.cards)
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

func (d *dashboard) begin() {
	if !d.netOn {
		d.startRun(nil)
		return
	}
	p := d.plan
	p.seconds = d.seconds
	if p.host {
		code, err := pairingCode()
		if err != nil {
			message("网卡压测", err.Error(), true)
			return
		}
		p.code = code
	}
	if err := p.validate(); err != nil {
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
		pair, err := p.connect(ctx)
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
func (d *dashboard) startRun(pair *link) {
	d.mem = ramInfo()
	if d.full {
		d.values[1] = max(64, d.mem.limit())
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
	if v[1] > d.mem.limit() {
		if pair != nil {
			pair.Close()
		}
		message("内存分配", "当前内存不足，可分配上限为 "+capacity(d.mem.limit())+"。请调低或选择最大值。", true)
		return
	}
	d.runSeconds = d.seconds
	d.netRun = pair != nil
	if pair != nil {
		d.runSeconds = pair.seconds
		d.runRate = pair.mbps
	}
	d.resultNIC = d.plan.local
	d.review = false
	d.testedCard = d.selected
	d.ramLimit = d.mem.limit()
	d.target = v[1]
	d.covered, d.firstWrite, d.checked = 0, 0, 0
	d.record = nil
	d.activeStart = time.Time{}
	d.peaks = [3]float64{-1, -1, -1}
	d.stopping = false
	d.status = ""
	d.lastCount = 0
	d.run = launch(config{cpu: v[0], ram: v[1], gpu: v[2], duration: time.Duration(d.runSeconds) * time.Second, link: pair, cpuJob: processJob("CPU"), watchdog: 8 * time.Second}, processJob("RAM"), d.card().stress)
	d.start = d.run.started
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
		d.run.stop()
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
	case err := <-d.run.done:
		d.end = time.Now()
		if active := d.run.active.Load(); active != nil {
			d.activeStart = *active
			if !d.stopping && err == nil {
				d.end = active.Add(time.Duration(d.runSeconds) * time.Second)
			}
		}
		d.bound = int(d.run.pinned.Load())
		d.covered = d.run.touched.Load()
		d.firstWrite = d.run.written.Load()
		d.checked = d.run.checked.Load()
		verified := d.run.verified.Load()
		gpuEmpty := d.enabled[2] && d.run.dispatch.Load() == 0
		netEmpty := d.netRun && (d.run.sent.Load() == 0 || d.run.received.Load() == 0)
		d.run = nil
		d.meter = traffic{}
		d.review = len(d.record) > 0
		d.status = "压测完成"
		if d.enabled[0] && d.bound < len(d.workers) {
			d.status = "已结束 · 部分线程未绑定"
		}
		if verified < uint64(d.target)*mib {
			d.status = "首轮校验未完成"
		}
		if d.covered < uint64(d.target)*mib {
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
func (d *dashboard) sample(s sample) {
	if d.run != nil && d.activeStart.IsZero() {
		if active := d.run.active.Load(); active != nil {
			d.activeStart = *active
			d.lastGPU = *active
			d.previous = traffic{at: *active}
		}
	}
	d.mem = s.mem
	if !d.busy() && d.full {
		d.values[1] = max(64, d.mem.limit())
	}
	r := reading{at: s.at, loads: [3]float64{s.cpu, -1, -1}, dispatch: -1, tx: -1, rx: -1}
	d.sampleNetwork(&r)
	if s.mem.total > 0 {
		r.loads[1] = 100 * (1 - float64(s.mem.available)/float64(s.mem.total))
	}
	if load, ok := s.gpu[d.card().id]; ok {
		r.loads[2] = load
	}
	if d.run != nil && s.at.After(d.start) {
		active := !d.activeStart.IsZero() && !s.at.Before(d.activeStart)
		r.phase = "内存填充"
		if active {
			r.phase = "压测"
			if d.enabled[0] {
				r.working = d.run.reportedThreads()
			}
		} else if d.netRun && d.run.written.Load() >= uint64(d.target)*mib {
			r.phase = "等待对端"
		}
		for i, v := range r.loads {
			d.peaks[i] = max(d.peaks[i], v)
		}
		if active && d.enabled[2] {
			count := d.run.dispatch.Load()
			if dt := s.at.Sub(d.lastGPU).Seconds(); dt > 0.15 {
				r.dispatch = float64(count-d.lastCount) / dt
				d.lastGPU = s.at
				d.lastCount = count
			}
		}
		r.checked = d.run.checked.Load()
		r.written = d.run.written.Load()
		r.touched = d.run.touched.Load()
		d.record = append(d.record, r)
	}
	d.live = append(d.live, r)
	if len(d.live) > 61 {
		d.live = d.live[1:]
	}
}

func clockText(seconds int) string {
	if seconds >= 3600 {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}
func metric(v float64, suffix string) string {
	if v < 0 {
		return "—"
	}
	return fmt.Sprintf("%.0f%s", v, suffix)
}
func shortSize(n uint64) string {
	if n < 1<<30 {
		return fmt.Sprintf("%d MiB", n/mib)
	}
	return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
}
func capacity(m int) string {
	if m == maxMiB {
		return "1 TiB"
	}
	if m < 1024 {
		return fmt.Sprintf("%d MiB", m)
	}
	return fmt.Sprintf("%g GiB", float64(m)/1024)
}
func (d *dashboard) paint(c *canvas) {
	c.fill(box{0, 0, 1060, 708}, 0, bg)
	c.fill(box{26, 20, 38, 38}, 11, mint)
	c.line(ink, 2.8, pt(31, 39), pt(38, 39), pt(43, 28), pt(48, 50), pt(53, 39), pt(59, 39))
	c.txt(76, 17, 140, 42, "PulseLite", 25, 700, primary, 0)
	c.fill(box{212, 28, 1, 22}, 0, track)
	c.txt(230, 19, 240, 40, "硬件冒烟测试", 16, 500, secondary, 0)
	c.dot(808, 39, 7, 0x12332e)
	c.dot(808, 39, 3, mint)
	mode, title := "实时监测", "实时负载"
	if d.review {
		mode, title = "结果回看", "本次负载"
	}
	c.txt(823, 20, 90, 38, mode, 14, 500, mint, 0)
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
		c.txt(134, 87, 105, 32, button, 14, 500, mint, 1)
	}
	if d.inspecting() {
		idx := d.cursorIndex()
		if idx >= 0 {
			hint = d.rows()[idx].at.Format("15:04:05") + "   ·   历史采样"
		}
	}
	c.txt(302, 86, 372, 34, hint, 13, 400, dim, 2)
	for i := 0; i < 3; i++ {
		d.chart(c, i, 128+121*i)
	}
	d.networkChart(c)
	if d.input.kind != 0 {
		d.drawEditor(c)
	} else {
		d.settings(c)
	}
	d.summary(c)
}
func (d *dashboard) hot(id int, color uintptr) uintptr {
	if d.hover == id {
		return track
	}
	return color
}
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

func (d *dashboard) chart(c *canvas, i, y int) {
	c.card(box{26, y, 648, 112})
	color := accents[i]
	c.icon(i, 45, y+8)
	c.txt(85, y+7, 62, 32, []string{"CPU", "内存", "GPU"}[i], 17, 600, primary, 0)
	rows, idx := d.rows(), d.cursorIndex()
	model, detail := d.cpu, fmt.Sprintf("%d 组 · %d 线程", len(d.groups), len(d.workers))
	if d.run != nil && d.enabled[0] {
		detail = fmt.Sprintf("已绑定 %d/%d", d.run.pinned.Load(), len(d.workers))
		if d.run.active.Load() == nil {
			detail = "等待内存就绪"
			if d.target == 0 {
				detail = "等待启动"
			}
		}
	} else if d.review && d.bound > 0 {
		detail = fmt.Sprintf("已绑定 %d/%d", d.bound, len(d.workers))
	}
	switch i {
	case 1:
		model = "物理内存"
		if d.mem.total > 0 {
			total := float64(d.mem.total) / (1 << 30)
			used := float64(d.mem.total-d.mem.available) / (1 << 30)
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
		model = a.name
		detail = ""
		if a.vram >= mib {
			detail = fmt.Sprintf("%.1f GB 显存", float64(a.vram)/(1<<30))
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
	if i == 0 && d.run != nil && d.enabled[0] && d.run.active.Load() != nil {
		small = fmt.Sprintf("活跃线程 %d/%d", d.run.reportedThreads(), len(d.workers))
	} else if i == 0 && d.review && d.bound > 0 && idx >= 0 && rows[idx].phase == "压测" {
		small = fmt.Sprintf("活跃线程 %d/%d", rows[idx].working, len(d.workers))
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
				label = shortSize(uint64(val) * mib)
				label = "最大 " + label
			}
			if !d.busy() {
				label += " ›"
				c.fill(regions[ramEdit], 7, d.hot(ramEdit, edge))
			}
			limit := d.mem.limit()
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

func (d *dashboard) summary(c *canvas) {
	c.card(box{26, 614, 648, 70})
	title, sub := "准备就绪", "先写满目标内存，再启动其余负载并计时。请留意设备温度。"
	if !d.enabled[1] {
		sub = "未勾选内存，开始后直接进入计时压测。请留意设备温度。"
	}
	hue := uintptr(secondary)
	if d.pending != nil {
		title, sub = "正在连接 "+d.plan.remote, "配对后先填充内存，双方就绪再计时，按 Esc 取消"
		if d.plan.host {
			title = "等待配对    " + d.plan.local.addr.Addr().String() + "    配对码   " + d.plan.code
			sub = "请在另一台电脑选连接端，输入上方 IP 和配对码。两分钟后自动取消。"
		}
		hue = mint
	} else if d.status != "" || d.run != nil {
		title = d.status
		if d.run != nil {
			if t := d.run.active.Load(); t == nil {
				goal := uint64(d.target) * mib
				written, touched := d.run.written.Load(), d.run.touched.Load()
				title = "正在准备压测"
				progress := 0.0
				if goal > 0 {
					label, current := "分配内存", touched
					if touched >= goal {
						label, current = "写入内存", written
					}
					title = fmt.Sprintf("%s   %.1f%%    ·    %s / %s", label, float64(current)*100/float64(goal), shortSize(current), shortSize(goal))
					progress = float64(touched+written) / float64(2*goal)
				}
				if d.netRun && written >= goal {
					title = "本机已就绪，等待对端"
				}
				if d.stopping {
					title = "正在停止…"
				}
				c.txt(46, 619, 606, 30, title, 16, 600, blue, 0)
				c.txt(46, 646, 606, 28, "准备阶段不计时    ·    正式压测 "+clockText(d.runSeconds)+"    ·    Esc 停止", 13, 400, secondary, 0)
				c.fill(box{45, 679, int(progress * 610), 3}, 1, blue)
				return
			} else {
				elapsed := time.Since(*t)
				title = "压测中   " + clockText(max(0, d.runSeconds-int(elapsed.Seconds()))) + "  剩余"
				if d.stopping || elapsed >= time.Second*time.Duration(d.runSeconds) {
					title = "正在停止…"
				}
				c.fill(box{45, 679, int(min(1.0, elapsed.Seconds()/float64(d.runSeconds)) * 610), 3}, 1, mint)
			}
		} else if !d.activeStart.IsZero() {
			title += "   " + clockText(int(d.end.Sub(d.activeStart).Seconds()))
		} else if d.stopping {
			title += "   ·   未进入计时压测"
		}
		hue = mint
		if d.status == "压测异常" {
			hue = red
		}
		parts := []string{}
		ramPeak := -1.0
		for i, name := range []string{"CPU", "内存", "GPU"} {
			peak := d.peaks[i]
			if i == 1 {
				ramPeak = peak
			}
			if peak >= 0 {
				parts = append(parts, name+" "+metric(peak, "%"))
			}
		}
		sub = "本次峰值    " + strings.Join(parts, "    /    ")
		if len(parts) == 0 {
			sub = "暂无完整采样"
		}
		if d.target > 0 {
			written, checked := d.firstWrite, d.checked
			if d.run != nil {

				written = d.run.written.Load()
				checked = d.run.checked.Load()
			}
			if written == uint64(d.target)*mib {
				title += "    内存已写满 " + shortSize(written)
			} else {
				title += "    目标 " + shortSize(uint64(d.target)*mib)
			}
			sub = "首轮已写 " + shortSize(written) + "    ·    累计校验 " + shortSize(checked) + "    ·    内存峰值 " + metric(ramPeak, "%")
		}
		if !d.busy() && len(d.record) > 0 {
			c.fill(regions[save], 8, d.hot(save, edge))
			c.txt(535, 632, 120, 36, "导出 CSV", 14, 500, primary, 1)
		}
	}
	c.txt(46, 619, 480, 30, title, 16, 600, hue, 0)
	c.txt(46, 646, 485, 28, sub, 13, 400, secondary, 0)
}
