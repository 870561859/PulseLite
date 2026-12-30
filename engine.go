package main

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const mib = 1 << 20

type config struct {
	cpuJob        workload
	watchdog      time.Duration
	cpu, ram, gpu int // CPU and GPU duty in percent, RAM in MiB. Zero disables a test.
	duration      time.Duration
	link          *link
	workers       []workload
	fill          []workload
}

type memory struct{ total, available, commitFree uint64 }

// Use both physical and commit headroom. Large servers need a bounded
// OS reserve so that the usable share does not shrink with installed RAM.
func (m memory) reserve() uint64 { return max(uint64(1024*mib), min(m.total/64, 4<<30)) }
func (m memory) limit() int {
	free := min(m.available, m.commitFree)
	if free <= m.reserve() {
		return 0
	}
	return int(min(free-m.reserve(), uint64(maxMiB)*mib)/(64*mib)) * 64
}

type session struct {
	active                                                        atomic.Pointer[time.Time]
	heartbeat                                                     atomic.Int64
	started                                                       time.Time
	pinned                                                        atomic.Int32
	lastWork                                                      []atomic.Int64
	recentCPU                                                     atomic.Int32
	lastReport                                                    atomic.Int64
	stop                                                          context.CancelFunc
	done                                                          chan error
	verified, checked, dispatch, written, touched, sent, received atomic.Uint64
}

type workload func(context.Context, *session, int) error

func newSession(threads int) *session {
	return &session{started: time.Now(), lastWork: make([]atomic.Int64, threads)}
}

func (s *session) workingThreads() int32 {
	cutoff := int64(time.Since(s.started) - time.Second)
	var count int32
	for i := range s.lastWork {
		if last := s.lastWork[i].Load(); last > 0 && last >= cutoff {
			count++
		}
	}
	return count
}

func (s *session) reportedThreads() int32 {
	if last := s.lastReport.Load(); last == 0 || time.Since(s.started)-time.Duration(last) > time.Second {
		return 0
	}
	return s.recentCPU.Load()
}

func launch(c config, ram, gpu workload) *session {
	ctx, cancel := context.WithCancelCause(context.Background())
	s := newSession(len(c.workers))
	s.stop = func() { cancel(context.Canceled) }
	s.done = make(chan error, 1)
	go func() {
		var wg sync.WaitGroup
		start := func(child context.Context, job workload, amount int) {
			if amount == 0 || child.Err() != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := job(child, s, amount)
				if child.Err() == nil {
					if err == nil {
						err = fmt.Errorf("负载进程提前退出")
					}
					cancel(err)
				}
			}()
		}
		defer func() {
			cancel(context.Canceled)
			if c.link != nil {
				c.link.Close()
			}
			wg.Wait()
			cause := context.Cause(ctx)
			if cause == context.Canceled {
				cause = nil
			}
			s.done <- cause
		}()
		if c.watchdog > 0 {
			go s.watchUI(ctx, cancel, c.watchdog)
		}
		// During preparation only RAM is active. Continue verifying the same
		// allocation until the whole run ends. Never proceed on cancellation.
		if c.ram > 0 {
			start(ctx, ram, c.ram)
			if err := s.waitFill(ctx, uint64(c.ram)*mib); err != nil {
				cancel(err)
				return
			}
		}
		if c.link != nil {
			if err := c.link.awaitReady(ctx); err != nil {
				cancel(err)
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		s.active.Store(&now)
		load, finish := context.WithTimeout(ctx, c.duration)
		defer finish()
		cpu := c.cpuJob
		if cpu == nil {
			cpu = c.localCPU
		}
		start(load, cpu, c.cpu)
		start(load, gpu, c.gpu)
		if c.link != nil {
			start(load, c.link.transfer, c.link.mbps)
		}
		<-load.Done()
	}()
	return s
}

func (s *session) waitFill(ctx context.Context, target uint64) error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	last := time.Now()
	var progress uint64
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		written := s.written.Load()
		if written >= target {
			return nil
		}
		current := s.touched.Load() + written
		if current != progress {
			progress = current
			last = time.Now()
		}
		if time.Since(last) > 60*time.Second {
			return fmt.Errorf("内存填充已停滞 60 秒，未启动后续负载")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func (s *session) beat() { s.heartbeat.Store(int64(time.Since(s.started))) }
func (s *session) watchUI(ctx context.Context, cancel context.CancelCauseFunc, limit time.Duration) {
	tick := time.NewTicker(limit / 4)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if time.Since(s.started)-time.Duration(s.heartbeat.Load()) > limit {
				cancel(fmt.Errorf("窗口长时间未响应，已停止全部负载"))
				return
			}
		}
	}
}

func (c config) localCPU(ctx context.Context, s *session, duty int) error {
	old := runtime.GOMAXPROCS(0)
	var wg sync.WaitGroup
	run := func(f workload) {
		wg.Add(1)
		go func() { defer wg.Done(); f(ctx, s, duty) }()
	}
	if len(c.workers) == 0 {
		for i := 0; i < old; i++ {
			run(burn)
		}
	} else {
		slots := len(c.workers) + len(c.fill) + 4
		if slots > old {
			runtime.GOMAXPROCS(slots)
			defer runtime.GOMAXPROCS(old)
		}
		for _, worker := range c.workers {
			run(worker)
		}
		if duty == 100 {
			for _, f := range c.fill {
				run(f)
			}
		}
	}
	wg.Wait()
	return nil
}

func rest(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// Stagger idle windows across logical processors. Use the absolute phase
// of a shared clock so a late wake-up cannot shift future windows.
const cpuPeriod = 500 * time.Millisecond

func idleWindow(elapsed time.Duration, slot, count, duty int) time.Duration {
	if duty >= 100 {
		return 0
	}
	offset := cpuPeriod * time.Duration(slot) / time.Duration(count)
	phase := (elapsed + offset) % cpuPeriod
	if phase < cpuPeriod*time.Duration(duty)/100 {
		return 0
	}
	return cpuPeriod - phase
}

var sink atomic.Uint64

func burn(ctx context.Context, s *session, duty int) error {
	return burnSlot(ctx, s, duty, -1, time.Sleep)
}

func burnSlot(ctx context.Context, s *session, duty, slot int, sleep func(time.Duration)) error {
	count := max(1, len(s.lastWork))
	var last time.Duration
	x, y, z := 1.1, 1.2, 1.3
	for ctx.Err() == nil {
		elapsed := time.Since(s.started)
		if idle := idleWindow(elapsed, max(slot, 0), count, duty); idle > 0 {
			sleep(min(idle, 50*time.Millisecond))
			continue
		}
		for i := 0; i < 16384; i++ {
			x = math.Sqrt(x*1.01 + y)
			y = math.Sqrt(y*1.02 + z)
			z = math.Sqrt(z*1.03 + x)
		}
		if last == 0 || elapsed-last >= 25*time.Millisecond {
			sink.Store(math.Float64bits(x + y + z))
			if slot >= 0 {
				s.lastWork[slot].Store(int64(elapsed))
			}
			last = elapsed
		}
	}
	return nil
}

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

func memoryTest(ctx context.Context, s *session, size int, stats func() memory, alloc func() (block, error)) error {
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
func exerciseRAM(ctx context.Context, s *session, size int, stats func() memory, alloc func() (block, error), lanes int, bind func(int)) error {
	m := stats()
	if size < 64 || size%64 != 0 || size > maxMiB || uint64(size)*mib+m.reserve()*3/4 > min(m.available, m.commitFree) {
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
	const chunk = blockMiB * mib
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
		floor := m.reserve() * 3 / 4
		if m.available < floor+pending+chunk || m.commitFree < floor+chunk {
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
						if min(m.available, m.commitFree) < m.reserve()*3/4 {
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
