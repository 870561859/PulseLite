package hardware

import (
	"context"
	"time"

	"github.com/yusufpapurcu/wmi"
)

type thermometers struct{ cpu, zone, gpu probe }

func (t *thermometers) start(ctx context.Context, m *Monitor) {
	go t.cpu.run(ctx, readCPU, 15*time.Second)
	go t.zone.run(ctx, readZone, 15*time.Second)
	go t.gpu.run(ctx, func() (Celsius, string) {
		id := m.gpuID()
		return adapterTemperature(id), id
	}, time.Second)
}

func (t *thermometers) sample(at time.Time, id string) Temperatures {
	return Temperatures{CPU: t.cpu.get(at, ""), Zone: t.zone.get(at, ""), GPU: t.gpu.get(at, id), AdapterID: id}
}

func readCPU() (Celsius, string) {
	const query = "SELECT Identifier,Name,Value FROM Sensor WHERE SensorType='Temperature'"
	for _, ns := range []string{`root\LibreHardwareMonitor`, `root\OpenHardwareMonitor`} {
		var sensors []cpuSensor
		if wmi.QueryNamespace(query, &sensors, ns) == nil {
			if c := hottestCPU(sensors); c != 0 {
				return c, ""
			}
		}
	}
	return 0, ""
}

// Firmware thermal zones often measure the chassis, not a CPU package.
// Both providers below return tenths of a kelvin.
func readZone() (Celsius, string) {
	var zones []struct{ CurrentTemperature uint32 }
	var hot Celsius
	if wmi.QueryNamespace("SELECT CurrentTemperature FROM MSAcpi_ThermalZoneTemperature", &zones, `root\wmi`) == nil {
		for _, z := range zones {
			hot = max(hot, zoneCelsius(z.CurrentTemperature))
		}
	}
	if hot == 0 {
		var counters []struct{ HighPrecisionTemperature uint32 }
		if wmi.QueryNamespace("SELECT HighPrecisionTemperature FROM Win32_PerfRawData_Counters_ThermalZoneInformation", &counters, `root\cimv2`) == nil {
			for _, z := range counters {
				hot = max(hot, zoneCelsius(z.HighPrecisionTemperature))
			}
		}
	}
	return hot, ""
}
