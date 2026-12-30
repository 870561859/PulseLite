package main

import (
	"context"
	"fmt"
	"runtime"
	"syscall"
	"time"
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

type adapter struct {
	name, id string
	ptr      *com
	vram     uint64
}

func adapters() []adapter {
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
	var list []adapter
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
		list = append(list, adapter{windows.UTF16ToString(d.name[:]), fmt.Sprintf("0x%08x_0x%08x", d.high, d.low), a, d.video})
	}
	return list
}

// Each lane performs dependent floating point operations and stores
// a result in a device buffer so the driver cannot elide the workload.
const shader = `
RWBuffer<float4> result : register(u0);
[numthreads(64, 1, 1)]
void main(uint3 id : SV_DispatchThreadID) {
 float4 x = frac((float)id.x * float4(0.1341, 0.2743, 0.4191, 0.7113));
 [unroll] for(int i=0; i<96; ++i) {
   x = frac(x.yzwx * x.wxyz + x * 1.13579 + 0.127);
 }
 result[id.x] = x;
}
`

func compile() (*com, error) {
	if compileShader.Find() != nil {
		return nil, fmt.Errorf("系统缺少 d3dcompiler_47.dll")
	}
	var blob, messages *com
	entry, _ := syscall.BytePtrFromString("main")
	target, _ := syscall.BytePtrFromString("cs_5_0")
	code := []byte(shader)
	hr, _, _ := compileShader.Call(uintptr(unsafe.Pointer(&code[0])), uintptr(len(code)), 0, 0, 0, uintptr(unsafe.Pointer(entry)), uintptr(unsafe.Pointer(target)), 0, 0, uintptr(unsafe.Pointer(&blob)), uintptr(unsafe.Pointer(&messages)))
	if messages != nil {
		defer messages.release()
	}
	if failed(hr) {
		return nil, fmt.Errorf("显卡计算着色器编译失败 (0x%08X)", uint32(hr))
	}
	return blob, nil
}

func (a adapter) stress(ctx context.Context, s *session, duty int) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if a.ptr == nil || createDevice.Find() != nil {
		return fmt.Errorf("未找到 Direct3D 11 硬件设备")
	}
	var dev, dc *com
	feature := uint32(0xb000) // D3D_FEATURE_LEVEL_11_0
	hr, _, _ := createDevice.Call(uintptr(unsafe.Pointer(a.ptr)), 0, 0, 0, uintptr(unsafe.Pointer(&feature)), 1, 7, uintptr(unsafe.Pointer(&dev)), 0, uintptr(unsafe.Pointer(&dc)))
	if failed(hr) {
		return fmt.Errorf("显卡需要支持 Direct3D 11.0 (0x%08X)", uint32(hr))
	}
	defer dev.release()
	defer dc.release()
	blob, err := compile()
	if err != nil {
		return err
	}
	defer blob.release()
	var cs, buf, uav *com
	if failed(dev.invoke(18, blob.invoke(3), blob.invoke(4), 0, uintptr(unsafe.Pointer(&cs)))) {
		return fmt.Errorf("无法创建 GPU 计算着色器")
	}
	defer cs.release()
	const groups = 512
	const elements = 64 * groups
	desc := [6]uint32{elements * 16, 0, 0x80, 0, 0, 0}
	if failed(dev.invoke(3, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&buf)))) {
		return fmt.Errorf("无法创建显存缓冲区")
	}
	defer buf.release()
	view := [5]uint32{2, 1, 0, elements, 0} // R32G32B32A32_FLOAT, BUFFER
	if failed(dev.invoke(8, uintptr(unsafe.Pointer(buf)), uintptr(unsafe.Pointer(&view)), uintptr(unsafe.Pointer(&uav)))) {
		return fmt.Errorf("无法创建显存写入视图")
	}
	defer uav.release()
	query := [2]uint32{} // D3D11_QUERY_EVENT
	// At maximum duty keep a second small batch queued so that the GPU
	// need not wait for the CPU to wake up between submissions.
	type job struct {
		event     *com
		count     int
		submitted time.Time
	}
	slots := 1
	if duty == 100 {
		slots = 2
	}
	jobs := make([]job, slots)
	for i := range jobs {
		if failed(dev.invoke(24, uintptr(unsafe.Pointer(&query)), uintptr(unsafe.Pointer(&jobs[i].event)))) {
			return fmt.Errorf("无法创建 GPU 完成事件")
		}
		defer jobs[i].event.release()
	}
	dc.invoke(69, uintptr(unsafe.Pointer(cs)), 0, 0)
	dc.invoke(68, 0, 1, uintptr(unsafe.Pointer(&uav)), 0)
	batch := 1
	submit := func(j *job) {
		j.submitted = time.Now()
		j.count = batch
		for i := 0; i < batch; i++ {
			dc.invoke(41, groups, 1, 1)
		}
		dc.invoke(28, uintptr(unsafe.Pointer(j.event)))
		dc.invoke(111) // ID3D11DeviceContext::Flush
	}
	for i := range jobs {
		if ctx.Err() == nil {
			submit(&jobs[i])
		}
	}
	for index := 0; ctx.Err() == nil; index = (index + 1) % slots {
		j := &jobs[index]
		start := j.submitted
		event := j.event
		var ready uint32
		for {
			r := dc.invoke(29, uintptr(unsafe.Pointer(event)), uintptr(unsafe.Pointer(&ready)), 4, 0)
			if failed(r) || time.Since(start) > 5*time.Second {
				return fmt.Errorf("GPU 计算超时或设备丢失，已停止")
			}
			if r == 0 && ready != 0 {
				break
			}
			if ctx.Err() != nil {
				return nil
			}
			time.Sleep(500 * time.Microsecond)
		}
		s.dispatch.Add(uint64(j.count))
		busy := time.Since(start) / time.Duration(slots)
		if busy < 4*time.Millisecond {
			batch = min(j.count*2, 256)
		} else if busy > 10*time.Millisecond {
			batch = max(1, j.count/2)
		}
		rest(ctx, busy*time.Duration(100-duty)/time.Duration(duty))
		if ctx.Err() == nil {
			submit(j)
		}
	}
	return nil
}
