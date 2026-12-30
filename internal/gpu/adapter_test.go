package gpu

import "testing"

func TestNoSoftwareGPU(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		vendor, device, flags uint32
		skip                  bool
	}{
		{"Microsoft Basic Render Driver", 0, 0, 0, true},
		{"Basic", 0x1414, 0x8c, 0, true}, {"other", 0, 0, 2, true},
		{"AMD", 0x1002, 1, 0, false}, {"integrated", 0x8086, 0, 0, false},
	} {
		if softwareAdapter(tc.name, tc.vendor, tc.device, tc.flags) != tc.skip {
			t.Fatal(tc)
		}
	}
}
