package ui

import (
	"fmt"
	"strings"
	"time"

	"pulselite/internal/settings"
	"pulselite/internal/stress"
)

func (d *dashboard) summary(c *canvas, snap stress.Snapshot) {
	c.card(box{26, 614, 648, 70})
	title, sub := "准备就绪", "先写满目标内存，再启动其余负载并计时。请留意设备温度。"
	if !d.enabled[1] {
		sub = "未勾选内存，开始后直接进入计时压测。请留意设备温度。"
	}
	hue := uintptr(secondary)
	if d.pending != nil {
		title, sub = "正在连接 "+d.plan.Remote, "配对后先填充内存，双方就绪再计时，按 Esc 取消"
		if d.plan.Host {
			title = "等待配对    " + d.plan.Local.Addr.Addr().String() + "    配对码   " + d.plan.Code
			sub = "请在另一台电脑选连接端，输入上方 IP 和配对码。两分钟后自动取消。"
		}
		hue = mint
	} else if d.status != "" || d.run != nil {
		title = d.status
		if d.run != nil {
			if t := snap.ActiveAt; t.IsZero() {
				goal := uint64(d.target) * settings.MiB
				written, touched := snap.Written, snap.Touched
				title = "正在准备压测"
				progress := 0.0
				if goal > 0 {
					label, current := "分配内存", touched
					if touched >= goal {
						label, current = "写入内存", written
					}
					title = fmt.Sprintf("%s   %.1f%%    ·    %s / %s", label, float64(current)*100/float64(goal), shortSize(current), shortSize(goal))
					progress = float64(touched+written) / float64(2*goal)
				}
				if d.netRun && written >= goal {
					title = "本机已就绪，等待对端"
				}
				if d.stopping {
					title = "正在停止…"
				}
				c.txt(46, 619, 606, 30, title, 16, 600, blue, 0)
				c.txt(46, 646, 606, 28, "准备阶段不计时    ·    正式压测 "+clockText(d.runSeconds)+"    ·    Esc 停止", 13, 400, secondary, 0)
				c.fill(box{45, 679, int(progress * 610), 3}, 1, blue)
				return
			} else {
				elapsed := time.Since(t)
				title = "压测中   " + clockText(max(0, d.runSeconds-int(elapsed.Seconds()))) + "  剩余"
				if d.stopping || elapsed >= time.Second*time.Duration(d.runSeconds) {
					title = "正在停止…"
				}
				c.fill(box{45, 679, int(min(1.0, elapsed.Seconds()/float64(d.runSeconds)) * 610), 3}, 1, mint)
			}
		} else if !d.activeStart.IsZero() {
			title += "   " + clockText(int(d.end.Sub(d.activeStart).Seconds()))
		} else if d.stopping {
			title += "   ·   未进入计时压测"
		}
		hue = mint
		if d.status == "压测异常" {
			hue = red
		}
		parts := []string{}
		ramPeak := -1.0
		for i, name := range []string{"CPU", "内存", "GPU"} {
			peak := d.peaks[i]
			if i == 1 {
				ramPeak = peak
			}
			if peak >= 0 {
				parts = append(parts, name+" "+metric(peak, "%"))
			}
		}
		sub = "本次峰值    " + strings.Join(parts, "    /    ")
		if len(parts) == 0 {
			sub = "暂无完整采样"
		}
		if d.target > 0 {
			written, checked := d.firstWrite, d.checked
			if d.run != nil {
				written = snap.Written
				checked = snap.Checked
			}
			if written == uint64(d.target)*settings.MiB {
				title += "    内存已写满 " + shortSize(written)
			} else {
				title += "    目标 " + shortSize(uint64(d.target)*settings.MiB)
			}
			sub = "首轮已写 " + shortSize(written) + "    ·    累计校验 " + shortSize(checked) + "    ·    内存峰值 " + metric(ramPeak, "%")
		}
		if !d.busy() && len(d.record) > 0 {
			c.fill(regions[save], 8, d.hot(save, edge))
			c.txt(535, 632, 120, 36, "导出 CSV", 14, 500, primary, 1)
		}
	}
	c.txt(46, 619, 480, 30, title, 16, 600, hue, 0)
	c.txt(46, 646, 485, 28, sub, 13, 400, secondary, 0)
}
