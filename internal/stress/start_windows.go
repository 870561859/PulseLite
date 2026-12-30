package stress

import (
	"context"
	"time"

	"pulselite/internal/gpu"
	"pulselite/internal/network"
)

// Plan selects the requested loads. A zero amount disables that load.
type Plan struct {
	CPU, RAMMiB, GPU int
	Duration         time.Duration
	Adapter          gpu.Adapter
	Link             *network.Link
}

// Start hands ownership of a paired connection to the Session.
// The UI must call Beat while it services messages.
func Start(p Plan) *Session {
	c := config{
		cpu: p.CPU, ram: p.RAMMiB, gpu: p.GPU,
		duration: p.Duration, link: p.Link,
		cpuJob: processJob("CPU"), watchdog: 8 * time.Second,
	}
	return launch(c, processJob("RAM"), func(ctx context.Context, s *Session, duty int) error {
		return p.Adapter.Stress(ctx, duty, &s.dispatch)
	})
}
