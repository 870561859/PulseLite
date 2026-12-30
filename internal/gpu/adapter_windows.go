package gpu

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	createFactory = windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	createDevice  = windows.NewLazySystemDLL("d3d11.dll").NewProc("D3D11CreateDevice")
	compileShader = windows.NewLazySystemDLL("d3dcompiler_47.dll").NewProc("D3DCompile")
)

// COM interface pointers own one reference. Vtable indices follow dxgi.h
// and d3d11.h, including the inherited IUnknown methods.
type com struct{ vtbl *[128]uintptr }

//go:uintptrescapes
func (obj *com) invoke(index int, args ...uintptr) uintptr {
	p := obj.vtbl
	r, _, _ := syscall.SyscallN(p[index], append([]uintptr{uintptr(unsafe.Pointer(obj))}, args...)...)
	return r
}

func (obj *com) release() {
	if obj != nil {
		obj.invoke(2)
	}
}

func failed(hr uintptr) bool { return int32(hr) < 0 }

type Adapter struct {
	Name, ID string
	ptr      *com
	VRAM     uint64
}

func Adapters() []Adapter {
	if createFactory.Find() != nil {
		return nil
	}
	iid := windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var factory *com
	hr, _, _ := createFactory.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if failed(hr) {
		return nil
	}
	defer factory.release()
	var list []Adapter
	for i := uintptr(0); ; i++ {
		var a *com
		if failed(factory.invoke(12, i, uintptr(unsafe.Pointer(&a)))) {
			break
		}
		var d struct {
			name                             [128]uint16
			vendor, device, subsys, revision uint32
			video, system, shared            uint64
			low, high, flags                 uint32
		}
		if failed(a.invoke(10, uintptr(unsafe.Pointer(&d)))) || softwareAdapter(windows.UTF16ToString(d.name[:]), d.vendor, d.device, d.flags) {
			a.release()
			continue
		}
		list = append(list, Adapter{windows.UTF16ToString(d.name[:]), fmt.Sprintf("0x%08x_0x%08x", d.high, d.low), a, d.video})
	}
	return list
}

// Close releases the COM reference acquired by Adapters.
func (a Adapter) Close() { a.ptr.release() }
