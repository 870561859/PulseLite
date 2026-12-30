package hardware

import (
	"testing"

	"pulselite/internal/settings"
)

func TestLimit(t *testing.T) {
	for _, v := range []struct{ total, free, commit, want int }{
		{8192, 500, 8000, 0}, {8192, 6000, 900, 0}, {8192, 1180, 6000, 128},
		{16384, 8192, 8000, 6976}, {65536, 50000, 63000, 48960},
	} {
		m := Memory{uint64(v.total) * settings.MiB, uint64(v.free) * settings.MiB, uint64(v.commit) * settings.MiB}
		if got := m.LimitMiB(); got != v.want {
			t.Errorf("LimitMiB %v got %d", v, got)
		}
	}
}

func TestServerLimits(t *testing.T) {
	for _, tc := range []struct {
		total, free, commit uint64
		want                int
	}{
		{1024, 1024, 1024, 1020 * 1024}, {2048, 1500, 1500, settings.MaxMiB}, {1024, 800, 128, 124 * 1024}, {32, 30, 30, 29 * 1024},
	} {
		m := Memory{tc.total << 30, tc.free << 30, tc.commit << 30}
		if got := m.LimitMiB(); got != tc.want {
			t.Errorf("LimitMiB %v got %d", tc, got)
		}
	}
}
