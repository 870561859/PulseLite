package stress

import (
	"context"
	"os"
	"testing"
	"time"

	"pulselite/internal/hardware"
	"pulselite/internal/settings"
)

func TestAllocate(t *testing.T) {
	b, err := allocate()
	if err != nil {
		t.Fatal(err)
	}
	b.data[len(b.data)-1] = 1
	b.free()
}

func TestVirtualMemorySweep(t *testing.T) {
	if os.Getenv("PULSE_RAM_TEST") != "1" {
		t.Skip("opt-in virtual memory test")
	}
	size := min(256, hardware.ReadMemory().LimitMiB())
	if size < 64 {
		t.Skip("insufficient memory headroom")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	s := new(Session)
	done := make(chan error, 1)
	go func() { done <- ramTest(ctx, s, size) }()
	start := time.Now()
	goal := uint64(size) * settings.MiB
	for s.touched.Load() != goal && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	t.Logf("touched %d MiB after %v", s.touched.Load()/settings.MiB, time.Since(start))
	for s.verified.Load() != goal && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	t.Logf("first write %d, verified %d MiB after %v", s.written.Load()/settings.MiB, s.verified.Load()/settings.MiB, time.Since(start))
	if s.touched.Load() != goal || s.written.Load() != goal || s.verified.Load() != goal {
		t.Fatal("incomplete sweep")
	}
}
