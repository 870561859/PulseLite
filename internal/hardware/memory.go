// Package hardware models hardware capacity and samples Windows performance counters.
package hardware

import "pulselite/internal/settings"

type Memory struct{ Total, Available, CommitFree uint64 }

// Use both physical and commit headroom. Large servers need a bounded
// OS reserve so that the usable share does not shrink with installed RAM.
func (m Memory) Reserve() uint64 { return max(uint64(1024*settings.MiB), min(m.Total/64, 4<<30)) }

// LimitMiB rounds the usable allocation down to a complete 64 MiB step.
func (m Memory) LimitMiB() int {
	free := min(m.Available, m.CommitFree)
	if free <= m.Reserve() {
		return 0
	}
	return int(min(free-m.Reserve(), uint64(settings.MaxMiB)*settings.MiB)/(64*settings.MiB)) * 64
}
