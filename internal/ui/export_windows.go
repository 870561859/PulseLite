package ui

import (
	"bytes"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"

	"pulselite/internal/settings"
)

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
	buf.WriteString("\ufeff时间,CPU利用率(%),物理内存占用(%),GPU利用率(%),GPU计算批次/秒,累计内存校验(MiB),首轮已写(MiB),已触页(MiB),发送(Mbps),接收(Mbps),阶段,CPU活跃线程数,CPU温度(°C),GPU温度(°C),系统热区温度(°C)\r\n")
	for _, r := range rows {
		buf.WriteString(r.at.Format("2006-01-02 15:04:05.000"))
		for _, v := range []float64{r.loads[0], r.loads[1], r.loads[2], r.dispatch} {
			buf.WriteByte(',')
			if v >= 0 {
				fmt.Fprintf(&buf, "%.2f", v)
			}
		}
		fmt.Fprintf(&buf, ",%d,%d,%d", r.checked/settings.MiB, r.written/settings.MiB, r.touched/settings.MiB)
		for _, v := range []float64{r.tx, r.rx} {
			buf.WriteByte(',')
			if v >= 0 {
				fmt.Fprintf(&buf, "%.3f", v)
			}
		}
		fmt.Fprintf(&buf, ",%s,%d", r.phase, r.working)
		for _, i := range []int{0, 2, 1} {
			buf.WriteByte(',')
			if temp := r.temps[i]; temp != 0 {
				fmt.Fprintf(&buf, "%.1f", temp.Degrees())
			}
		}
		buf.WriteString("\r\n")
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
