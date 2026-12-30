package ui

import (
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user  = windows.NewLazySystemDLL("user32.dll")
	gdi   = windows.NewLazySystemDLL("gdi32.dll")
	plus  = windows.NewLazySystemDLL("gdiplus.dll")
	procs = map[string]*windows.LazyProc{}
	fonts = map[[2]int]uintptr{}
	scale = 1.0
)

func proc(d *windows.LazyDLL, name string) *windows.LazyProc {
	p := procs[name]
	if p == nil {
		p = d.NewProc(name)
		procs[name] = p
	}
	return p
}

type rect struct{ l, t, r, b int32 }
type point struct{ x, y int32 }
type box struct{ x, y, w, h int }

func (b box) has(x, y int) bool { return x >= b.x && x < b.x+b.w && y >= b.y && y < b.y+b.h }
func px(i int) int32            { return int32(math.Round(float64(i) * scale)) }
func u(i int) uintptr           { return uintptr(px(i)) }
func pt(x, y int) point         { return point{px(x), px(y)} }
func (b box) toRect() rect      { return rect{px(b.x), px(b.y), px(b.x + b.w), px(b.y + b.h)} }

type label struct {
	box
	text                string
	size, weight, align int
	color               uintptr
}

type canvas struct {
	g      uintptr
	labels []label
}

func startDraw(dc uintptr) *canvas {
	c := &canvas{}
	proc(plus, "GdipCreateFromHDC").Call(dc, uintptr(unsafe.Pointer(&c.g)))
	proc(plus, "GdipSetSmoothingMode").Call(c.g, 4)
	return c
}

func (c *canvas) finish(dc uintptr) {
	proc(plus, "GdipDeleteGraphics").Call(c.g)
	proc(gdi, "SetBkMode").Call(dc, 1)
	for _, l := range c.labels {
		key := [2]int{l.size, l.weight}
		font := fonts[key]
		if font == 0 {
			family := "Microsoft YaHei UI"
			if l.weight >= 700 {
				family = "Segoe UI"
			}
			font, _, _ = proc(gdi, "CreateFontW").Call(u(-l.size), 0, 0, 0, uintptr(l.weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide(family))))
			fonts[key] = font
		}
		old, _, _ := proc(gdi, "SelectObject").Call(dc, font)
		rgb := l.color
		proc(gdi, "SetTextColor").Call(dc, (rgb&255)<<16|rgb&0xff00|rgb>>16&255)
		r := l.toRect()
		proc(user, "DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(l.text))), 0xffffffff, uintptr(unsafe.Pointer(&r)), uintptr(0x8824|l.align))
		proc(gdi, "SelectObject").Call(dc, old)
	}
}

func (c *canvas) txt(x, y, w, h int, s string, size, weight int, color uintptr, align int) {
	c.labels = append(c.labels, label{box{x, y, w, h}, s, size, weight, align, color})
}

const (
	bg        = 0x0b1017
	panel     = 0x131b25
	edge      = 0x253141
	track     = 0x2b394a
	primary   = 0xf2f6fb
	secondary = 0xacbbcd
	dim       = 0x8496ae
	mint      = 0x45e4b5
	blue      = 0x64abff
	purple    = 0xba93ff
	red       = 0xff797d
	ink       = 0x09211d
)

var accents = []uintptr{mint, blue, purple, amber}

func (c *canvas) brush(color uintptr) uintptr {
	var brush uintptr
	proc(plus, "GdipCreateSolidFill").Call(0xff000000|color, uintptr(unsafe.Pointer(&brush)))
	return brush
}

func (c *canvas) fill(b box, r int, color uintptr) {
	if b.w <= 0 || b.h <= 0 {
		return
	}
	brush := c.brush(color)
	defer proc(plus, "GdipDeleteBrush").Call(brush)
	r = min(r, b.w/2, b.h/2)
	if r <= 0 {
		proc(plus, "GdipFillRectangleI").Call(c.g, brush, u(b.x), u(b.y), u(b.w), u(b.h))
	} else if b.w == b.h && b.w == r*2 {
		proc(plus, "GdipFillEllipseI").Call(c.g, brush, u(b.x), u(b.y), u(b.w), u(b.h))
	} else {
		var path uintptr
		proc(plus, "GdipCreatePath").Call(0, uintptr(unsafe.Pointer(&path)))
		d := 2 * r
		for i, p := range [4][2]int{{0, 0}, {b.w - d, 0}, {b.w - d, b.h - d}, {0, b.h - d}} {
			proc(plus, "GdipAddPathArcI").Call(path, u(b.x+p[0]), u(b.y+p[1]), u(d), u(d), uintptr(math.Float32bits(float32(180+i*90))), uintptr(math.Float32bits(90)))
		}
		proc(plus, "GdipClosePathFigure").Call(path)
		proc(plus, "GdipFillPath").Call(c.g, brush, path)
		proc(plus, "GdipDeletePath").Call(path)
	}
}

func (c *canvas) dot(x, y, r int, color uintptr) { c.fill(box{x - r, y - r, 2 * r, 2 * r}, r, color) }
func (c *canvas) line(color uintptr, width float32, p ...point) {
	if len(p) < 2 {
		return
	}
	var pen uintptr
	proc(plus, "GdipCreatePen1").Call(0xff000000|color, uintptr(math.Float32bits(width*float32(scale))), 2, uintptr(unsafe.Pointer(&pen)))
	proc(plus, "GdipSetPenLineJoin").Call(pen, 2)
	proc(plus, "GdipDrawLinesI").Call(c.g, pen, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)))
	proc(plus, "GdipDeletePen").Call(pen)
}

func (c *canvas) area(color uintptr, points []point, top, bottom int) {
	if len(points) < 2 {
		return
	}
	a, b := point{0, px(top)}, point{0, px(bottom)}
	var brush uintptr
	proc(plus, "GdipCreateLineBrushI").Call(uintptr(unsafe.Pointer(&a)), uintptr(unsafe.Pointer(&b)), 0x64000000|color, 0x09000000|color, 0, uintptr(unsafe.Pointer(&brush)))
	points = append(points, point{points[len(points)-1].x, b.y}, point{points[0].x, b.y})
	proc(plus, "GdipFillPolygonI").Call(c.g, brush, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)), 0)
	proc(plus, "GdipDeleteBrush").Call(brush)
}

func (c *canvas) card(b box) {
	c.fill(b, 16, edge)
	c.fill(box{b.x + 1, b.y + 1, b.w - 2, b.h - 2}, 15, panel)
}

func (c *canvas) check(x, y int, color uintptr) {
	c.line(color, 2, pt(x-5, y), pt(x-1, y+4), pt(x+6, y-4))
}

func (c *canvas) icon(i, x, y int) {
	color := accents[i]
	c.fill(box{x, y, 30, 30}, 8, []uintptr{0x193833, 0x192f49, 0x302844, 0x423121}[i])
	x += 15
	y += 15
	outline := func(w, h int) {
		c.line(color, 1.6, pt(x-w, y-h), pt(x+w, y-h), pt(x+w, y+h), pt(x-w, y+h), pt(x-w, y-h))
	}
	switch i {
	case 0:
		outline(6, 6)
		outline(2, 2)
		for j := -4; j <= 4; j += 4 {
			for _, d := range []int{-1, 1} {
				c.line(color, 1.4, pt(x+j, y+d*6), pt(x+j, y+d*9))
				c.line(color, 1.4, pt(x+d*6, y+j), pt(x+d*9, y+j))
			}
		}
	case 1:
		outline(9, 5)
		for j := -5; j <= 5; j += 5 {
			c.fill(box{x + j - 1, y - 2, 2, 4}, 0, color)
			c.fill(box{x + j - 1, y + 6, 2, 2}, 0, color)
		}
	case 3:
		outline(8, 6)
		for j := -4; j <= 4; j += 4 {
			c.line(color, 1.8, pt(x+j, y-5), pt(x+j, y-1))
		}
		c.line(color, 2, pt(x-4, y+8), pt(x+4, y+8))
	case 2:
		outline(9, 6)
		c.dot(x-3, y, 4, color)
		c.dot(x-3, y, 2, 0x302844)
		for j := -2; j <= 2; j += 4 {
			c.line(color, 1.4, pt(x+3, y+j), pt(x+6, y+j))
		}
		c.line(color, 1.6, pt(x-6, y+8), pt(x+2, y+8))
	}
}

// At most two extrema per pixel column for long runs. The source rows
// stay intact for CSV and cursor lookup.
func appendPoint(line []point, p point) []point {
	n := len(line)
	if n >= 2 && line[n-2].x == p.x {
		hi := max(line[n-2].y, line[n-1].y, p.y)
		line[n-2].y = min(line[n-2].y, line[n-1].y, p.y)
		line[n-1].y = hi
		return line
	}
	return append(line, p)
}

func wide(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }
