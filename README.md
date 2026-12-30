# PulseLite 1.3.1 · 硬件冒烟测试

Windows 10 / 11 x64 单文件程序。双击 `PulseLite.exe` 即可，无需安装 Go、管理员权限或后台服务。启动后只监测，点击「开始压测」才会运行。请先保存工作，留意散热。程序没有温度传感器读数或过热自动停止功能。

![PulseLite 1.3 在 112 个逻辑处理器、256 GB 内存的服务器上进行 CPU 和内存联合压测，右侧为 Windows 任务管理器](docs/pulselite-1.3.png)

上图为 1.3 版实机测试。PulseLite 已写满设定的 225.31 GiB。右侧任务管理器显示整机内存占用 91%，CPU 利用率 100%。

## 新服务器冒烟测试

1. 点「一键满载」，选好正式测试时长，点「开始压测」。如果启用了网卡，程序会先完成双机配对。
2. 勾选内存时，先逐页分配，再完整写入一次目标容量。这时 CPU 卡片显示「等待内存就绪」。内存读写本身会使用部分 CPU。准备期间可以按 Esc 取消。
3. 等首轮写满后，内存继续循环读写校验，同时启动勾选的 CPU、GPU、网卡压测并开始倒计时。未勾选内存时跳过本机填充。如果双机配对，双方均需就绪。设置 24 小时即正式压测 24 小时，准备时间另计。
4. 结束后查看曲线、首轮已写、累计校验量和结束状态。首轮写满仅说明已经写入全部目标容量，完整读回校验还需要时间。若提示「首轮校验未完成」，请延长测试时长。CSV 中的「阶段」区分内存填充、等待对端及压测。

界面、内存和 CPU 分进程运行，任务管理器可能同时显示三个 PulseLite.exe，分发时只需一个文件。停止测试会结束负载子进程。内存填充连续 60 秒没有进度会中止，不再启动其他负载。界面连续约 8 秒未发送心跳时，仍在运行的控制程序会请求停止负载。该保护无法处理整机冻结。主程序退出时，子进程通过管道断开检测退出。

## 一键满载

- 默认选中可用的 CPU、内存、GPU，CPU 和 GPU 目标为 100%，内存自动取当时的可分配上限，时长 30 秒。可点「一键满载」恢复。网卡需手动配对，启用后会一起测试。
- 「清空」可取消全部勾选。拖动滑块会启用对应项目。显卡默认选择专用显存较大的设备，可在实时页切换。
- 点击内存容量，直接键入数值替换，例如 `256` 表示 256 GiB，`512M` 表示 512 MiB，`1T` 表示 1 TiB。步进 64 MiB。点击「最大」会在开始时重新计算上限。
- 点击「自定义」直接键入测试时长，按 Enter 或点确定。支持 1 秒到 24 小时，例如 `90`、`10:30`、`01:30:00`、`2h30m`。两段时间按分、秒解释。
- 窗口在前台时按 Esc，或点击「停止压测」提前结束。实时页显示最近 60 秒。结束后回看整轮曲线，鼠标移入查看对应采样。开始下一轮或关闭程序前点「导出 CSV」保存本轮数据，未获取的指标留空。无自动上传。

## 网卡双向压测

真实网卡吞吐测试需要两台设备。在获准的同一私有 IPv4 子网内使用，满速流量可能影响其他业务。建议用专用测试网络。

1. 两端均使用 1.3 或 1.3.1 版，与 1.2 及更早版本的配对协议不兼容。如需只测网络，可先清空本地项目。点「局域网配对」，多网卡时点本机地址栏切换。
2. A 选「等待端」，启用后点「开始压测」。下方显示本机 IP 和临时 8 位配对码，等待 2 分钟。等待期间不加载其他硬件。
3. B 选「连接端」，输入 A 的 IP 和配对码，启用后点「开始压测」。等待端需允许来自对端的 TCP 47531。程序不更改防火墙规则。
4. 配对后两端各自准备内存，先完成的一方最多等待对端 30 分钟。双方都就绪后启动计时压测，取双方较短时长及较低速率。任一端提前停止会关闭连接，另一端会提示中断。再次运行需要新配对码。

单条 TCP 连接双向并发，不传本地文件。可选每方向 100 Mbps、1 Gbps、10 Gbps、满速（软件上限 100 Gbps）。实际速率取决于网卡、对端、协议、交换设备和 CPU 调度，单连接可能达不到链路标称速度。网卡压测时曲线显示本程序有效收发吞吐，其余时间为所选网卡系统收发速率。单位为 Mbps。

## 如何读数

- CPU 卡片显示系统忙碌时间占比，设置区显示目标。按 Windows 处理器组的有效掩码为每个逻辑处理器安排一个锁定的系统线程，跨组汇总 GetSystemTimes。100% 目标下，每组再启动一个低优先级计算线程填补调度空隙，不计入绑定数。卡片右上角「已绑定」表示 Windows 接受的绑定数与目标数。失败的线程仍参与运算，未绑定会在结果中提示。数值不会强行改写为 100%。若任务管理器仍较低，请比较仅选 CPU 的连续 30 秒实测、已绑定数、全部逻辑处理器图和实际频率。
- 1.3.1 在 CPU 目标低于 100% 时将各线程的休息时间错开。90% 表示每个 CPU 计算线程在一个周期内计划计算 90% 的时间，内存校验等工作还会使用 CPU。100% 档持续计算。
- 「活跃线程」显示最近一秒内执行过计算的 CPU 工作线程数，包含在这段时间内曾短暂休息的线程。超过一秒没有收到子进程报告时显示 0。CSV 的「CPU活跃线程数」可与系统 CPU 利用率一起查看。若占用率再次长时间下降，保存 CSV，并记下任务管理器里的 CPU 速度及各进程占用，便于定位。
- 物理内存曲线为整机占用。程序使用可用物理内存和剩余提交额度的较小值，扣除系统预留量并按 64 MiB 向下取整，单次最多 1 TiB。预留量为总内存的 1/64，至少 1 GiB、至多 4 GiB。安装 1 TiB 内存的机器不能将全部 1 TiB 分给本进程。运行期间余量过低会保护性停止。
- 内存每块 16 MiB，每 4 个逻辑处理器安排 1 路并发，最少 1 路、最多 32 路，跨处理器组分配。先为每个 4 KiB 页写入标记，再检查标记并全量写入，后续每轮验证旧数据再写新数据。已触页表示访问过的页容量，系统可能换出或压缩内存，实际物理占用看内存曲线。首轮已写记录完成全块写入的容量，累计校验量包含多轮。倒计时从首轮写满且已配对的对端也就绪后开始。
- GPU 需要 Direct3D 功能级别 11.0 和系统 d3dcompiler_47.dll。排除 Microsoft Basic Render Driver 等软件适配器，找不到可用硬件时跳过显卡测试。满载时双批次流水提交。采样取所选显卡最忙引擎的使用率。Windows GPU Engine 计数器不可用时，改为显示每秒完成的计算批次。
- 测试结束仅表示流程完成，不保证硬件无故障，也不保证每个瞬间均达到设定负载。长时间测试请自行监测温度。

## 通过 Git 更新 Windows 开发机

在已安装 Git 和 Go 1.23 或以上版本的 Windows x64 开发机上，首次使用可在 PowerShell 中执行以下命令。

```powershell
git clone https://github.com/870561859/PulseLite.git
cd PulseLite
.\update.cmd
```

以后关闭这个目录下运行的 PulseLite，双击 `update.cmd` 即可。脚本在干净的 `main` 分支上执行 `git pull --ff-only origin main`，运行默认测试，编译成功后替换同目录下的 `PulseLite.exe`。有本地改动或分支分叉时会停止。更新不会自动启动压测。命令行自动化可用 `.\update.cmd --no-pause`。

## 源码与构建

源码、测试与图标资源都在模块根目录。`engine.go` 管理分阶段启动、计时和停止逻辑，`worker_windows.go` 管理 CPU 和内存子进程，`cpu_windows.go` 管理处理器组与线程绑定，`network.go` 负责配对和传输，`options.go` 解析输入，`controls_windows.go` 提供设置及网卡曲线，`monitor_windows.go` 采样及管理内存，`gpu_windows.go` 调用 DXGI 和 D3D11，`main_windows.go`、`draw_windows.go` 和 `dashboard_windows.go` 负责窗口、绘制及交互。

在安装 Go 1.23 或以上版本的 Windows x64 PowerShell 中进入源码目录运行下列命令。1.3.1 使用 Go 1.27.4 构建。

```powershell
go mod download
go test ./...
go run .
go build -trimpath -ldflags="-s -w -H windowsgui" -o PulseLite.exe .
```

在 Linux 上可测试通用逻辑并交叉编译。

```sh
go mod download
go test ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H windowsgui" -o PulseLite.exe .
```

`engine_test.go` 覆盖先写满再计时、资源限制、校验、清理、窗口超时和取消。`hardware_windows_test.go` 覆盖 Windows 内存分配、采样、计数器聚合、回看和 CSV。`network_test.go` 通过本机回环验证配对、限速、停止，并覆盖大容量和时长解析。默认跳过 CPU 满载、内存全量读写、负载子进程和 GPU 负载测试。在 Windows 上可选下列短测。

```powershell
$env:PULSE_RAM_TEST = "1"
go test -count=1 -run TestVirtualMemorySweep -v .
Remove-Item Env:PULSE_RAM_TEST
$env:PULSE_CHILD_TEST = "1"
go test -count=1 -run TestWorkerProcesses -v .
Remove-Item Env:PULSE_CHILD_TEST
$env:PULSE_LIMITED_CPU_TEST = "1"
go test -count=1 -run TestLimitedCPU -v .
Remove-Item Env:PULSE_LIMITED_CPU_TEST
$env:PULSE_CPU_TEST = "1"
go test -count=1 -run TestPinnedCPU -v .
Remove-Item Env:PULSE_CPU_TEST
$env:PULSE_GPU_TEST = "1"
go test -count=1 -run TestWindows -v .
Remove-Item Env:PULSE_GPU_TEST
```

图标资源 `icon_windows_amd64.syso` 已包含在源码中。若需重建，运行 `go run icon.go` 和 `go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico pulse.ico -o icon_windows_amd64.syso`。

Windows 目标的 go vet 会在 allocate 函数中提示一次 unsafe.Pointer 转换。这里将 VirtualAlloc 的系统地址作为固定长度切片访问，退出工作线程前通过 VirtualFree 释放。修改时务必保持分配、访问长度和释放时机一致。
