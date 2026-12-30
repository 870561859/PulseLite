package hardware

import (
	"math"
	"testing"
	"time"
)

func TestTemperatureConversion(t *testing.T) {
	if zoneCelsius(3010) != 279 || celsius(42.89) != 429 || Celsius(429).Degrees() != 42.9 {
		t.Fatal("invalid temperature conversion")
	}
	for _, invalid := range []float64{0, -1, 255, 65535, math.NaN(), math.Inf(1)} {
		if celsius(invalid) != 0 {
			t.Fatalf("invalid reading accepted %v", invalid)
		}
	}
	if zoneCelsius(0) != 0 || zoneCelsius(0xffffffff) != 0 {
		t.Fatal("invalid firmware value")
	}
}

func TestCPUHotspot(t *testing.T) {
	sensors := []cpuSensor{
		{"/intelcpu/0/temperature/1", "CPU Core #1", 61},
		{"/intelcpu/1/temperature/0", "CPU Package", 68.75},
		{"/intelcpu/1/temperature/1", "CPU Core #1 Distance to TjMax", 85},
		{"/intelcpu/1/load/1", "CPU Core #1", 100},
		{"/intelcpu/1/temperature/3", "CPU Package", 255},
		{"/motherboard/0/temperature/2", "CPU", 99},
		{"/nvidiagpu/0/temperature/0", "GPU Core", 92},
	}
	if v := hottestCPU(sensors); v != 688 {
		t.Fatal("wrong CPU reading", v)
	}
	if hottestCPU(sensors[2:]) != 0 {
		t.Fatal("reported a non-CPU reading")
	}
	if hottestCPU([]cpuSensor{{"/amdcpu/0/temperature/0", "Tctl/Tdie", 55}}) != 550 {
		t.Fatal("AMD sensor")
	}
}

func TestStaleAndMismatchedTemperatures(t *testing.T) {
	var p probe
	now := time.Now()
	if p.get(now, "a") != 0 {
		t.Fatal("initial reading")
	}
	p.last.Store(&observation{now, 633, "a"})
	if p.get(now, "a") != 633 || p.get(now, "b") != 0 || p.get(now.Add(4*time.Second), "a") != 0 {
		t.Fatal("stale sensor or wrong adapter")
	}
}
