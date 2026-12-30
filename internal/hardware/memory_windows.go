package hardware

import "unsafe"

var memStatus = kernel.NewProc("GlobalMemoryStatusEx")

func ReadMemory() Memory {
	var ms struct {
		length, load                                  uint32
		total, free, page, commit, virt, avail, extra uint64
	}
	ms.length = uint32(unsafe.Sizeof(ms))
	ok, _, _ := memStatus.Call(uintptr(unsafe.Pointer(&ms)))
	if ok == 0 {
		return Memory{}
	}
	return Memory{ms.total, ms.free, ms.commit}
}
