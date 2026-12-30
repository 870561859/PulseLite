package stress

import (
	"context"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"pulselite/internal/hardware"
	"pulselite/internal/settings"
)

func allocate() (block, error) {
	p, e := windows.VirtualAlloc(0, blockMiB*settings.MiB, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if e != nil {
		return block{}, fmt.Errorf("内存分配失败，已停止")
	}
	// VirtualAlloc returns an address in unmanaged memory. The size is fixed,
	// no Go pointers are stored there, and exerciseRAM owns it until free.
	return block{unsafe.Slice((*uint64)(unsafe.Pointer(p)), blockMiB*settings.MiB/8), func() { windows.VirtualFree(p, 0, windows.MEM_RELEASE) }}, nil
}

func ramTest(ctx context.Context, s *Session, size int) error {
	groups := hardware.Groups()
	lanes := memoryLanes(hardware.LogicalCount(groups), size)
	return exerciseRAM(ctx, s, size, hardware.ReadMemory, allocate, lanes, func(i int) {
		runtime.LockOSThread()
		priority.Call(uintptr(windows.CurrentThread()), ^uintptr(0))
		if len(groups) > 1 {
			// Distribute first touch across groups, retaining the same threads for verification.
			groups[i%len(groups)].Bind()
		}
	})
}
