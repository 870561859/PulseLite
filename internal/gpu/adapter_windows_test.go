package gpu

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestAdapters(t *testing.T) {
	cards := Adapters()
	for _, a := range cards {
		defer a.Close()
		t.Log(a)
	}
	if os.Getenv("PULSE_GPU_TEST") != "1" {
		return
	}
	if len(cards) == 0 {
		t.Fatal("no adapters")
	}
	var completed atomic.Uint64
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := cards[0].Stress(ctx, 100, &completed); err != nil {
		t.Fatal(err)
	}
	if completed.Load() == 0 {
		t.Fatal("no completed work")
	}
	t.Log("completed", completed.Load())
}
