package gpu

import (
	"context"
	_ "embed"
	"fmt"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Each lane performs dependent floating point operations and stores
// a result in a device buffer so the driver cannot elide the workload.

//go:embed load.hlsl
var shader string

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

func (a Adapter) Stress(ctx context.Context, duty int, completed *atomic.Uint64) error {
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
		completed.Add(uint64(j.count))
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

func rest(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
