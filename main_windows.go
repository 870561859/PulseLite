package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	window  uintptr
	dash    *dashboard
	samples = make(chan sample, 8)
)

func message(title, text string, warn bool) {
	icon := uintptr(0x40)
	if warn {
		icon = 0x30
	}
	proc(user, "MessageBoxW").Call(window, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide(title+"  ·  PulseLite"))), icon)
}

type openFile struct {
	size                           uint32
	owner, instance                uintptr
	filter, custom                 *uint16
	maxCustom, index               uint32
	file                           *uint16
	maxFile                        uint32
	fileTitle                      *uint16
	maxTitle                       uint32
	dir, title                     *uint16
	flags                          uint32
	offset, extension              uint16
	ext                            *uint16
	data, hook, template, reserved uintptr
	reserved2, flagsEx             uint32
}

func csvContent(rows []reading) []byte {
	var buf bytes.Buffer
	buf.WriteString("\ufeff时间,CPU利用率(%),物理内存占用(%),GPU利用率(%),GPU计算批次/秒,累计内存校验(MiB),首轮已写(MiB),已触页(MiB),发送(Mbps),接收(Mbps),阶段,CPU活跃线程数\r\n")
	for _, r := range rows {
		buf.WriteString(r.at.Format("2006-01-02 15:04:05.000"))
		for _, v := range []float64{r.loads[0], r.loads[1], r.loads[2], r.dispatch} {
			buf.WriteByte(',')
			if v >= 0 {
				fmt.Fprintf(&buf, "%.2f", v)
			}
		}
		fmt.Fprintf(&buf, ",%d,%d,%d", r.checked/mib, r.written/mib, r.touched/mib)
		for _, v := range []float64{r.tx, r.rx} {
			buf.WriteByte(',')
			if v >= 0 {
				fmt.Fprintf(&buf, "%.3f", v)
			}
		}
		fmt.Fprintf(&buf, ",%s,%d\r\n", r.phase, r.working)
	}
	return buf.Bytes()
}

func exportCSV(rows []reading) {
	var path [1024]uint16
	name, _ := windows.UTF16FromString("PulseLite-" + rows[0].at.Format("20060102-150405") + ".csv")
	copy(path[:], name)
	filter := []uint16{'C', 'S', 'V', 0, '*', '.', 'c', 's', 'v', 0, 0}
	f := openFile{owner: window, filter: &filter[0], file: &path[0], maxFile: uint32(len(path)), ext: wide("csv"), flags: 0x8080a}
	f.size = uint32(unsafe.Sizeof(f))
	ok, _, _ := windows.NewLazySystemDLL("comdlg32.dll").NewProc("GetSaveFileNameW").Call(uintptr(unsafe.Pointer(&f)))
	if ok != 0 {
		if err := os.WriteFile(windows.UTF16ToString(path[:]), csvContent(rows), 0644); err != nil {
			message("导出失败", err.Error(), true)
		}
	}
}

func paint(hwnd uintptr) {
	var ps struct {
		dc              uintptr
		erase           int32
		area            rect
		restore, update int32
		reserved        [32]byte
	}
	dc, _, _ := proc(user, "BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer proc(user, "EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	mem, _, _ := proc(gdi, "CreateCompatibleDC").Call(dc)
	defer proc(gdi, "DeleteDC").Call(mem)
	bmp, _, _ := proc(gdi, "CreateCompatibleBitmap").Call(dc, u(1060), u(708))
	defer proc(gdi, "DeleteObject").Call(bmp)
	old, _, _ := proc(gdi, "SelectObject").Call(mem, bmp)
	defer proc(gdi, "SelectObject").Call(mem, old)
	c := startDraw(mem)
	dash.paint(c)
	c.finish(mem)
	proc(gdi, "BitBlt").Call(dc, 0, 0, u(1060), u(708), mem, 0, 0, 0xcc0020)
}

func invalidate() { proc(user, "InvalidateRect").Call(window, 0, 0) }

func wndProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 2: // WM_DESTROY
		dash.cancel()
		proc(user, "PostQuitMessage").Call(0)
	case 15:
		paint(hwnd)
	case 20:
		return 1
	case 0x102:
		dash.typeChar(rune(w))
		invalidate()
	case 0x100:
		if w == 27 {
			if dash.input.kind != 0 {
				dash.input = editor{}
			} else {
				dash.cancel()
			}
			invalidate()
		}
	case 0x113: // WM_TIMER
		if dash.run != nil {
			dash.run.beat()
		}
		changed := false
		for len(samples) > 0 {
			dash.sample(<-samples)
			changed = true
		}
		if dash.finish() || changed || dash.run != nil {
			invalidate()
		}
	case 0x200, 0x201:
		x, y := int(float64(int16(l))/scale), int(float64(int16(l>>16))/scale)
		old := dash.hover
		dash.hover = dash.hit(x, y)
		dash.cursorX = x
		if msg == 0x201 {
			dash.click(dash.hover, x)
			if dash.drag != 0 {
				proc(user, "SetCapture").Call(hwnd)
			}
		} else if dash.drag != 0 {
			dash.slide(dash.drag-slider, x)
		}
		if dash.hover != 0 && dash.hover != graph || dash.drag != 0 {
			hand, _, _ := proc(user, "LoadCursorW").Call(0, 32649)
			proc(user, "SetCursor").Call(hand)
		}
		if old != dash.hover || dash.hover == graph || dash.drag != 0 || msg == 0x201 {
			invalidate()
		}
	case 0x202, 0x215:
		if dash.drag != 0 {
			dash.drag = 0
			proc(user, "ReleaseCapture").Call()
			invalidate()
		}
	default:
		r, _, _ := proc(user, "DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return r
	}
	return 0
}

func main() {
	if workerMode() {
		os.Exit(workerMain())
	}
	runtime.LockOSThread()
	proc(user, "SetProcessDPIAware").Call()
	var token uintptr
	input := [3]uintptr{1, 0, 0}
	status, _, _ := proc(plus, "GdiplusStartup").Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&input[0])), 0)
	if status != 0 {
		message("启动失败", "无法初始化 GDI+。", true)
		return
	}
	defer proc(plus, "GdiplusShutdown").Call(token)
	dash = newDashboard()
	defer func() {
		for _, a := range dash.cards {
			a.ptr.release()
		}
		for _, f := range fonts {
			proc(gdi, "DeleteObject").Call(f)
		}
	}()
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := proc(user, "LoadCursorW").Call(0, 32512)
	icon, _, _ := proc(user, "LoadIconW").Call(instance, 1)
	class := struct {
		size, style                        uint32
		callback                           uintptr
		classExtra, windowExtra            int32
		instance, icon, cursor, background uintptr
		menu, name                         *uint16
		small                              uintptr
	}{callback: windows.NewCallback(wndProc), instance: instance, cursor: cursor, icon: icon, name: wide("PulseLiteWindow")}
	class.size = uint32(unsafe.Sizeof(class))
	if r, _, err := proc(user, "RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		message("注册窗口失败", err.Error(), true)
		return
	}
	var area rect
	proc(user, "SystemParametersInfoW").Call(48, 0, uintptr(unsafe.Pointer(&area)), 0)
	dpi := proc(user, "GetDpiForSystem")
	if dpi.Find() == nil {
		val, _, _ := dpi.Call()
		scale = float64(val) / 96
	}
	if area.b > 0 {
		scale = math.Min(scale, math.Min(float64(area.r-area.l-30)/1060, float64(area.b-area.t-64)/708))
	}
	const style = 0xca0000 // caption, system menu, minimize
	bounds := rect{0, 0, px(1060), px(708)}
	proc(user, "AdjustWindowRect").Call(uintptr(unsafe.Pointer(&bounds)), style, 0)
	width, height := bounds.r-bounds.l, bounds.b-bounds.t
	var err error
	window, _, err = proc(user, "CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class.name)), uintptr(unsafe.Pointer(wide("PulseLite 1.3.1  ·  硬件冒烟测试"))), style, uintptr(area.l+(area.r-area.l-width)/2), uintptr(area.t+(area.b-area.t-height)/2), uintptr(width), uintptr(height), 0, 0, instance, 0)
	if window == 0 {
		message("创建窗口失败", err.Error(), true)
		return
	}
	dark := uint32(1)
	windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute").Call(window, 20, uintptr(unsafe.Pointer(&dark)), 4)
	proc(user, "ShowWindow").Call(window, 5)
	proc(user, "SetTimer").Call(window, 1, 250, 0)
	go monitor(samples)
	var msg struct {
		window  uintptr
		message uint32
		w, l    uintptr
		time    uint32
		pt      point
		private uint32
	}
	for {
		ok, _, _ := proc(user, "GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		proc(user, "TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		proc(user, "DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
	if dash.run != nil {
		select {
		case <-dash.run.done:
		case <-time.After(time.Second):
			return
		}
	}
}
