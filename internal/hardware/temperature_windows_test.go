package hardware

import (
	"context"
	"testing"
	"time"
	"unsafe"

	"pulselite/internal/gpu"
)

func TestAdapterLayout(t *testing.T) {
	var data adapterPerfData
	if unsafe.Sizeof(data) != 64 || unsafe.Offsetof(data.temperature) != 56 || unsafe.Sizeof(adapterHandle{}) != 12 {
		t.Fatal("wrong D3DKMT layout")
	}
	a, ok := parseLUID("0x89abcdef_0x1234abcd")
	if !ok || a.high != 0x89abcdef || a.low != 0x1234abcd {
		t.Fatal(a, ok)
	}
	if _, ok := parseLUID("0x00000000_0x0001234e_other"); ok {
		t.Fatal("partial key matched")
	}
}

func TestMonitorTemperature(t *testing.T) {
	var m Monitor
	cards := gpu.Adapters()
	for _, a := range cards {
		defer a.Close()
	}
	if len(cards) > 0 {
		m.SelectGPU(cards[0].ID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	samples := make(chan Sample, 1)
	go m.Run(ctx, samples)
	for i := 0; i < 3; i++ {
		select {
		case <-ctx.Done():
			t.Fatal("sampling blocked")
		case s := <-samples:
			v := s.Temperatures
			t.Logf("CPU %.1f, zone %.1f, GPU %.1f (zero means unavailable)", v.CPU.Degrees(), v.Zone.Degrees(), v.GPU.Degrees())
			if v.AdapterID != m.gpuID() {
				t.Fatal("wrong adapter")
			}
		}
	}
}
