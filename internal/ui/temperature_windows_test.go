package ui

import (
	"strings"
	"testing"
	"time"

	"pulselite/internal/gpu"
	"pulselite/internal/hardware"
)

func TestTemperatureChartHidesGPUSelector(t *testing.T) {
	d := dashboard{cards: []gpu.Adapter{{ID: "first"}, {ID: "second"}}}
	b := regions[change]
	x, y := b.x+b.w/2, b.y+b.h/2
	if d.hit(x, y) != change {
		t.Fatal("expected GPU selector on the load chart")
	}
	d.click(switchChart, 0)
	d.click(d.hit(x, y), x)
	if d.card().ID != "first" {
		t.Fatal("hidden GPU selector changed the adapter")
	}
	d.click(switchChart, 0)
	d.click(d.hit(x, y), x)
	if d.card().ID != "second" {
		t.Fatal("GPU selector did not return with load chart")
	}
}

func TestTemperatureReview(t *testing.T) {
	start := time.Now()
	r := &testRun{done: make(chan error, 1)}
	d := dashboard{cards: []gpu.Adapter{{ID: "chosen"}}, start: start, run: r}
	d.sample(hardware.Sample{At: start.Add(-time.Second), Temperatures: hardware.Temperatures{CPU: 940}})
	if d.tempPeaks[0] != 0 {
		t.Fatal("idle peak included")
	}
	d.click(d.hit(150, 100), 150)
	if !d.showTemps || d.run != r || d.stopping {
		t.Fatal("cannot toggle during load")
	}
	d.sample(hardware.Sample{At: start.Add(time.Second), Temperatures: hardware.Temperatures{CPU: 700, Zone: 281, GPU: 631, AdapterID: "chosen"}})
	d.sample(hardware.Sample{At: start.Add(2 * time.Second), Temperatures: hardware.Temperatures{Zone: 282, GPU: 780, AdapterID: "other"}})
	if d.temperaturePeaks() != (temperatures{700, 282, 631}) || d.temperatureAtCursor() != (temperatures{0, 282, 0}) {
		t.Fatal("peaks or stale reading", d.temperaturePeaks(), d.temperatureAtCursor())
	}
	r.done <- nil
	if !d.finish() {
		t.Fatal("finish failed")
	}
	d.hover = graph
	d.cursorX = 215
	if d.temperatureAtCursor() != (temperatures{700, 281, 631}) {
		t.Fatal("cursor did not follow history")
	}
	csv := string(csvContent(d.record))
	if !strings.Contains(csv, ",70.0,63.1,28.1\r\n") || !strings.Contains(csv, ",,,28.2\r\n") {
		t.Fatal(csv)
	}
	d.click(switchChart, 150)
	if d.showTemps || !d.review {
		t.Fatal("lost review")
	}
}
