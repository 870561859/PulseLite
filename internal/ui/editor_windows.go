package ui

import (
	"fmt"
	"strings"

	"pulselite/internal/hardware"
	"pulselite/internal/network"
	"pulselite/internal/settings"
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
	net           network.Plan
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
		e.first = d.plan.Remote
		d.devices = network.Interfaces()
		found := false
		for _, n := range d.devices {
			if n == e.net.Local {
				found = true
			}
		}
		if !found {
			e.net.Local = network.NIC{}
			if len(d.devices) > 0 {
				e.net.Local = d.devices[0]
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
		if e.kind == netEdit && e.net.Host && (k == field || k == pin) {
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
			n, err := settings.ParseTime(e.first)
			if err != nil {
				message("自定义时长", err.Error(), true)
				return
			}
			d.duration = -1
			d.seconds = n
		case ramEdit:
			d.mem = hardware.ReadMemory()
			n, err := settings.ParseRAM(e.first)
			if err != nil {
				message("内存容量", err.Error(), true)
				return
			}
			if n > d.mem.LimitMiB() {
				message("内存容量", "本机当前可分配上限为 "+capacity(d.mem.LimitMiB())+"，已预留系统空间。", true)
				return
			}
			d.full = false
			d.values[1] = n
			d.enabled[1] = true
		case netEdit:
			e.net.Seconds = d.seconds
			e.net.Remote = e.first
			e.net.Code = e.second
			if e.net.Host {
				e.net.Code = "00000000"
			}
			if err := e.net.Validate(); err != nil {
				message("网卡配对", err.Error(), true)
				return
			}
			if e.net.Local != d.plan.Local {
				d.live = nil
				d.meter = traffic{}
			}
			d.plan = e.net
			d.monitor.SelectNIC(d.plan.Local.Index)
			d.netOn = true
		}
		*e = editor{}
	case field, pin:
		e.focus = id
		e.overwrite = true
	case waitSide, joinSide:
		e.net.Host = id == waitSide
		e.overwrite = true
		e.focus = field
	case nextNIC:
		for i, n := range d.devices {
			if e.net.Local == n {
				e.net.Local = d.devices[(i+1)%len(d.devices)]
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
				d.mem = hardware.ReadMemory()
				if d.mem.LimitMiB() < 64 {
					message("内存容量", "剩余内存不足", true)
					return
				}
				d.full = true
				d.values[1] = d.mem.LimitMiB()
				d.enabled[1] = true
				*e = editor{}
				return
			}
			e.first = []string{"16", "128", "512"}[i]
		default:
			e.net.Mbps = networkRates[i]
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
	if e.kind == netEdit && e.net.Host {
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
