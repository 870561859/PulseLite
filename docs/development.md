# PulseLite 开发指南

## 目录与依赖

根目录的 `main_windows.go` 只负责选择界面或负载子进程，并提供窗口版本号。`icon_windows_amd64.syso` 与入口放在一起，由 Go 链接到 EXE。构建命令仍以模块根目录为工作目录。

| 路径 | 维护内容 |
| --- | --- |
| `internal/ui/` | Win32 消息循环、设置、曲线、历史回看和 CSV 导出 |
| `internal/stress/` | 压测阶段、心跳、子进程通信、CPU 调度和内存读写校验 |
| `internal/hardware/` | 处理器组、物理内存与提交额度、CPU、GPU、网卡与温度采样 |
| `internal/gpu/` | DXGI 设备筛选、Direct3D 11 计算和编译时嵌入的 `load.hlsl` |
| `internal/network/` | 局域网配对、就绪握手、双向 TCP 传输和限速 |
| `internal/settings/` | 时长与内存单位解析、容量上限 |
| `tools/icon/`、`assets/` | 图标生成工具和 ICO 源文件 |
| `docs/` | 使用截图与开发说明 |

### 压测流程

1. `ui/run_windows.go` 读取选项。需要测试网卡时，先通过 `network.Plan.Connect` 完成配对。
2. `stress.Start` 启动会话。`session.go` 等待首轮内存完整写入，双机模式还要等待对端就绪。准备完成后才启动其余负载和倒计时。
3. `worker_windows.go` 用同一个 EXE 启动独立的 CPU 和内存子进程。配置和进度经管道传递。界面只通过 `Session.Snapshot` 读取压测进度。
4. `hardware.Monitor` 每秒提供整机采样。`ui/samples_windows.go` 合并采样与负载进度。网卡压测期间使用本轮传输的字节计数，其他时间使用所选网卡的系统计数。
5. 消息循环发送心跳。`Stop` 触发取消，`Done` 在负载退出后报告本次结果。界面进入回看状态。

### 温度采样

- `hardware/temperature_windows.go` 通过本机 WMI 查询已运行的传感器提供程序及系统热区。CPU 数据按硬件标识筛选，排除温差、上限及其他设备的同名测点。热区的十分之一开尔文转为摄氏度单独展示。
- `hardware/adapter_temperature_windows.go` 按所选 DXGI 适配器的 LUID 打开句柄，使用 [D3DKMTQueryAdapterInfo](https://learn.microsoft.com/windows-hardware/drivers/ddi/d3dkmthk/nf-d3dkmthk-d3dkmtqueryadapterinfo) 获取驱动性能数据。温度字段以 0.1 °C 为单位。
- 采样在后台运行。每个来源最多一个未完成的查询，界面不等待提供程序。超过 3 秒的缓存失效，缺少 CPU 或系统热区读数时每 15 秒重试。通过 `go test -run Temperature -v ./internal/hardware ./internal/ui` 检查读取、过期、图表切换和导出逻辑。

## Windows x64 开发

需要 Git 和 Go 1.23 或以上版本。1.4.0 使用 Go 1.27.4 构建。在仓库根目录打开 PowerShell，按需执行下列命令。

```powershell
go mod download
go mod verify
go fmt ./...
go test -count=1 ./...
go run .
go build -mod=readonly -trimpath -ldflags="-s -w -H windowsgui" -o PulseLite.exe .
```

测试文件与所属包放在同一目录，文件名以 `_test.go` 结尾。依赖 Windows 的实现和测试分别使用 `_windows.go` 与 `_windows_test.go` 后缀。默认测试跳过持续满载和大块内存测试。需要时可在可控环境中单独执行短测。

```powershell
$env:PULSE_RAM_TEST = "1"
go test -count=1 -run TestVirtualMemorySweep -v ./internal/stress
Remove-Item Env:PULSE_RAM_TEST
$env:PULSE_CHILD_TEST = "1"
go test -count=1 -run TestWorkerProcesses -v ./internal/stress
Remove-Item Env:PULSE_CHILD_TEST
$env:PULSE_LIMITED_CPU_TEST = "1"
go test -count=1 -run TestLimitedCPU -v ./internal/stress
Remove-Item Env:PULSE_LIMITED_CPU_TEST
$env:PULSE_CPU_TEST = "1"
go test -count=1 -run TestPinnedCPU -v ./internal/stress
Remove-Item Env:PULSE_CPU_TEST
$env:PULSE_GPU_TEST = "1"
go test -count=1 -run TestAdapters -v ./internal/gpu
Remove-Item Env:PULSE_GPU_TEST
```

在 Windows 上运行 `go vet ./...` 时，`internal/stress/memory_windows.go` 的 `allocate` 有一处已知的 `unsafe.Pointer` 提示。该函数将 VirtualAlloc 返回的地址映射为定长切片。修改内存逻辑时，需确保所有工作线程结束后才通过 VirtualFree 释放对应区块。

## Linux 测试与交叉编译

```sh
go mod download
go test -count=1 ./...
go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -mod=readonly -trimpath -ldflags="-s -w -H windowsgui" -o PulseLite.exe .
```

交叉编译只检查 Windows 目标能否构建。窗口、硬件采样与子进程的测试需要在 Windows 上运行。

## 重建图标

图标资源已随源码提交。修改图标时，从仓库根目录运行以下命令。

```powershell
go run ./tools/icon
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico assets/pulse.ico -o icon_windows_amd64.syso
```
