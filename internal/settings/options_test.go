package settings

import "testing"

func TestOptions(t *testing.T) {
	for k, want := range map[string]int{"1T": 1048576, "1024": 1048576, "64M": 64, "0.5G": 512, "1.5T": 0, "65M": 0, "1e30": 0, "-1": 0} {
		if v, _ := ParseRAM(k); v != want {
			t.Errorf("memory %s got %d", k, v)
		}
	}
	for k, want := range map[string]int{"90": 90, "12:10": 730, "1h30m": 5400, "24:00:00": 86400, "0": 0, "25h": 0, "2:61": 0, "30s": 30} {
		if v, _ := ParseTime(k); v != want {
			t.Errorf("duration %s got %d", k, v)
		}
	}
}
