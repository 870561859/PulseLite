//go:build ignore

// Run with go run icon.go to generate the Windows icon.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func logo(n int) []byte {
	curve := [][2]float64{{5, 19}, {12, 19}, {17, 8}, {22, 30}, {27, 19}, {33, 19}}
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			a, b := 0, 0
			for i := 0; i < 16; i++ {
				u, v := (float64(x)+(float64(i%4)+.5)/4)*38/float64(n), (float64(y)+(float64(i/4)+.5)/4)*38/float64(n)
				if math.Hypot(max(0, math.Abs(u-19)-8), max(0, math.Abs(v-19)-8)) > 11 {
					continue
				}
				a++
				for j, p := range curve[1:] {
					o := curve[j]
					dx, dy := p[0]-o[0], p[1]-o[1]
					t := max(0, min(1, ((u-o[0])*dx+(v-o[1])*dy)/(dx*dx+dy*dy)))
					if math.Hypot(u-o[0]-t*dx, v-o[1]-t*dy) < 1.65 {
						b++
						break
					}
				}
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(69 - 60*b/16), uint8(228 - 195*b/16), uint8(181 - 152*b/16), uint8(255 * a / 16)})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
func main() {
	sizes := []int{16, 32, 48, 64, 128, 256}
	var h, data bytes.Buffer
	binary.Write(&h, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	for _, n := range sizes {
		p := logo(n)
		h.Write([]byte{byte(n), byte(n), 0, 0, 1, 0, 32, 0})
		binary.Write(&h, binary.LittleEndian, []uint32{uint32(len(p)), uint32(6 + len(sizes)*16 + data.Len())})
		data.Write(p)
	}
	if err := os.WriteFile("pulse.ico", append(h.Bytes(), data.Bytes()...), 0644); err != nil {
		panic(err)
	}
}
