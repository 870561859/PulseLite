package stress

import (
	"context"
	"errors"
	"testing"
	"time"

	"pulselite/internal/hardware"
	"pulselite/internal/settings"
)

func TestPattern(t *testing.T) {
	data := make([]uint64, 1000)
	writePattern(data, 42)
	if verify(data, 42) != -1 {
		t.Fatal("bad pattern")
	}
	data[512] ^= 128
	if verify(data, 42) != 512 {
		t.Fatal("missed corruption")
	}
}

func TestRestoresMemory(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer stop()
	s := new(Session)
	count := 0
	err := memoryTest(ctx, s, 64, func() hardware.Memory {
		return hardware.Memory{Total: 8 << 30, Available: 5 << 30, CommitFree: 6 << 30}
	}, func() (block, error) {
		count++
		return block{make([]uint64, blockMiB*settings.MiB/8), func() { count-- }}, nil
	})
	if err != nil || count != 0 || s.checked.Load() == 0 {
		t.Fatal(err, count, s.checked.Load())
	}
}

func TestFailureCleanup(t *testing.T) {
	freed := false
	bad := errors.New("allocation failed")
	err := memoryTest(context.Background(), new(Session), 64, func() hardware.Memory {
		return hardware.Memory{Total: 8 << 30, Available: 5 << 30, CommitFree: 6 << 30}
	}, func() (block, error) {
		if freed {
			return block{}, bad
		}
		freed = true
		return block{make([]uint64, 100), func() { freed = false }}, nil
	})
	if !errors.Is(err, bad) || freed {
		t.Fatal("memory cleanup", err)
	}
}

func TestServerFill(t *testing.T) {
	m := hardware.Memory{Total: 256 << 30, Available: 249*1024*settings.MiB - 320*settings.MiB, CommitFree: 260 << 30}
	if m.LimitMiB() != 244*1024+704 || memoryLanes(112, m.LimitMiB()) != 28 {
		t.Fatal("unexpected server budget", m.LimitMiB())
	}
	data := make([]uint64, pageWords*8)
	markPages(data, 10)
	if checkPages(data, 10) != -1 {
		t.Fatal("page marker")
	}
	data[pageWords*3] ^= 4
	if checkPages(data, 10) != pageWords*3 {
		t.Fatal("missed damaged page")
	}
}

func TestFillSafetyStop(t *testing.T) {
	size := 64
	allocated, freed := 0, 0
	s := new(Session)
	err := exerciseRAM(context.Background(), s, size, func() hardware.Memory {
		free := uint64(4 << 30)
		if allocated >= 2 {
			free = 500 * settings.MiB
		}
		return hardware.Memory{Total: 8 << 30, Available: free, CommitFree: free}
	}, func() (block, error) { allocated++; return block{make([]uint64, 1024), func() { freed++ }}, nil }, 4, nil)
	if err == nil || freed != 2 || s.written.Load() != 0 || s.checked.Load() != 0 {
		t.Fatal(err, allocated, freed)
	}
}
