package hardware

import (
	"testing"
	"time"
)

func TestWindows(t *testing.T) {
	m := ReadMemory()
	if m.Total == 0 {
		t.Fatal("no memory information")
	}
	t.Log(CPUName(), m)
	var times CPUTimes
	times.Read(Groups())
	var p gpuMeter
	p.open()
	if p.query != 0 {
		defer closeQuery.Call(p.query)
	}
	time.Sleep(time.Second)
	t.Log("cpu", times.Read(Groups()), "gpu", p.read())
}

func TestGPUEngines(t *testing.T) {
	items := []counterItem{
		{name: wide("pid_1_luid_0x00000000_0x0000ABCD_phys_0_eng_0_engtype_3D"), value: 40},
		{name: wide("pid_2_luid_0x00000000_0x0000abcd_phys_0_eng_0_engtype_3D"), value: 35},
		{name: wide("pid_1_luid_0x00000000_0x0000abcd_phys_0_eng_1_engtype_Copy"), value: 60},
		{name: wide("pid_2_luid_0x00000000_0x0000abcd_phys_0_eng_2_engtype_Copy"), value: 98, status: 4},
		{name: wide("pid_2_luid_0x00000000_0x00001234_phys_0_eng_0_engtype_3D"), value: 101},
	}
	got := aggregate(items)
	if len(got) != 2 || got["0x00000000_0x0000abcd"] != 75 || got["0x00000000_0x00001234"] != 100 {
		t.Fatal(got)
	}
}
