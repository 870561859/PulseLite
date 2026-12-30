package hardware

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"time"
)

// Celsius holds a reading in tenths of a degree. Zero denotes a missing
// reading, including the placeholder returned by unsupported graphics drivers.
type Celsius int16

func celsius(degrees float64) Celsius {
	if !(degrees >= 0.1 && degrees <= 150) {
		return 0
	}
	return Celsius(math.Round(degrees * 10))
}

func (c Celsius) Degrees() float64 { return float64(c) / 10 }

type Temperatures struct {
	CPU, Zone, GPU Celsius
	AdapterID      string
}

type cpuSensor struct {
	Identifier, Name string
	Value            float32
}

// Only take readings attached directly to a processor. A board sensor named
// "CPU" or a drive's temperature must not become the CPU reading.
func hottestCPU(sensors []cpuSensor) Celsius {
	var hot Celsius
	for _, s := range sensors {
		parts := strings.Split(strings.Trim(strings.ToLower(s.Identifier), "/"), "/")
		if len(parts) != 4 || parts[2] != "temperature" {
			continue
		}
		// Some monitors also expose the margin to the thermal limit in °C.
		name := strings.ToLower(s.Name)
		if strings.Contains(name, "distance") || strings.Contains(name, "tjmax") || strings.Contains(name, "tj max") || strings.Contains(name, "margin") || strings.Contains(name, "limit") || strings.Contains(name, "温差") {
			continue
		}
		switch parts[0] {
		case "intelcpu", "amdcpu", "genericcpu":
			hot = max(hot, celsius(float64(s.Value)))
		}
	}
	return hot
}

type observation struct {
	at    time.Time
	value Celsius
	id    string
}

type probe struct{ last atomic.Pointer[observation] }

// Each source gets one independent poller. A blocked provider cannot delay
// the dashboard or spawn more inquiries. Drop late results and stale data.
func (p *probe) run(ctx context.Context, read func() (Celsius, string), retry time.Duration) {
	for ctx.Err() == nil {
		stamp := time.Now()
		value, id := read()
		p.last.Store(&observation{stamp, value, id})
		delay := time.Second
		if value == 0 {
			delay = retry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (p *probe) get(now time.Time, id string) Celsius {
	v := p.last.Load()
	if v == nil || v.id != id || now.Sub(v.at) > 3*time.Second {
		return 0
	}
	return v.value
}

func zoneCelsius(tenthsKelvin uint32) Celsius {
	return celsius((float64(tenthsKelvin) - 2731.5) / 10)
}
