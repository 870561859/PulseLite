package stress

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"time"

	"pulselite/internal/hardware"
	"pulselite/internal/settings"
)

const blockMiB = 16

type block struct {
	data []uint64
	free func()
}

func writePattern(data []uint64, seed uint64) {
	for i := range data {
		data[i] = (uint64(i) * 0x9e3779b97f4a7c15) ^ seed
	}
}

func verify(data []uint64, seed uint64) int {
	for i, v := range data {
		if v != ((uint64(i) * 0x9e3779b97f4a7c15) ^ seed) {
			return i
		}
	}
	return -1
}

func memoryLanes(cpus, size int) int {
	return min(32, max(1, cpus/4), max(1, size/blockMiB))
}

func memoryTest(ctx context.Context, s *Session, size int, stats func() hardware.Memory, alloc func() (block, error)) error {
	return exerciseRAM(ctx, s, size, stats, alloc, memoryLanes(runtime.GOMAXPROCS(0), size), nil)
}

const pageWords = 4096 / 8

func markPages(data []uint64, seed uint64) {
	for j := 0; j < len(data); j += pageWords {
		data[j] = seed + uint64(j)
	}
}

func checkPages(data []uint64, seed uint64) int {
	for j := 0; j < len(data); j += pageWords {
		if data[j] != seed+uint64(j) {
			return j
		}
	}
	return -1
}

// Touch one word in every Windows x64 page before the first full write.
// Page coverage, full writes and verified bytes are counted independently.
func exerciseRAM(ctx context.Context, s *Session, size int, stats func() hardware.Memory, alloc func() (block, error), lanes int, bind func(int)) error {
	m := stats()
	if size < 64 || size%64 != 0 || size > settings.MaxMiB || uint64(size)*settings.MiB+m.Reserve()*3/4 > min(m.Available, m.CommitFree) {
		return fmt.Errorf("可用内存不足，请降低分配量")
	}
	count := size / blockMiB
	blocks := make([]block, count)
	defer func() {
		for _, b := range blocks {
			if b.free != nil {
				b.free()
			}
		}
	}()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var failure error
	var once sync.Once
	fail := func(err error) { once.Do(func() { failure = err; stop() }) }
	var mu sync.Mutex
	var pending uint64
	const chunk = blockMiB * settings.MiB
	low := fmt.Errorf("系统剩余内存偏低，已保护性停止")
	// Serialize the budget check and commit, but fault pages in parallel.
	// Count committed blocks that may not yet appear in physical usage.
	commit := func(i int) error {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m := stats()
		floor := m.Reserve() * 3 / 4
		if m.Available < floor+pending+chunk || m.CommitFree < floor+chunk {
			return low
		}
		b, err := alloc()
		if err != nil {
			return err
		}
		pending += chunk
		blocks[i] = b
		return nil
	}
	bad := func(i, pos int) error { return fmt.Errorf("内存校验失败 · 偏移 %d 字节", i*chunk+pos*8) }
	var ready, all sync.WaitGroup
	ready.Add(lanes)
	all.Add(lanes)
	for lane := 0; lane < lanes; lane++ {
		go func() {
			defer all.Done()
			if bind != nil {
				bind(lane)
			}
			for i := lane; i < count && ctx.Err() == nil; i += lanes {
				if err := commit(i); err != nil {
					if ctx.Err() == nil {
						fail(err)
					}
					break
				}
				data := blocks[i].data
				markPages(data, uint64(i+1)*0x9e3779b97f4a7c15)
				s.touched.Add(uint64(len(data)) * 8)
				mu.Lock()
				pending -= chunk
				mu.Unlock()
			}
			ready.Done()
			ready.Wait()
			var lastCheck time.Time
			for pass := uint64(1); ctx.Err() == nil; pass++ {
				for i := lane; i < count; i += lanes {
					if ctx.Err() != nil {
						return
					}
					if lane == 0 && time.Since(lastCheck) > 100*time.Millisecond {
						lastCheck = time.Now()
						m := stats()
						if min(m.Available, m.CommitFree) < m.Reserve()*3/4 {
							fail(low)
							return
						}
					}
					data := blocks[i].data
					if pass == 1 {
						if pos := checkPages(data, uint64(i+1)*0x9e3779b97f4a7c15); pos >= 0 {
							fail(bad(i, pos))
							return
						}
					} else {
						if pos := verify(data, (pass-1)*0xa0761d6478bd642f+uint64(i)); pos >= 0 {
							fail(bad(i, pos))
							return
						}
						s.checked.Add(uint64(len(data)) * 8)
						if pass == 2 {
							s.verified.Add(uint64(len(data)) * 8)
						}
					}
					writePattern(data, pass*0xa0761d6478bd642f+uint64(i))
					if pass == 1 {
						s.written.Add(uint64(len(data)) * 8)
					}
				}
			}
		}()
	}
	all.Wait()
	return failure
}
