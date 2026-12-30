// Package stress coordinates memory preparation, timed workloads and cancellation.
package stress

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"pulselite/internal/network"
	"pulselite/internal/settings"
)

type config struct {
	cpuJob        workload
	watchdog      time.Duration
	cpu, ram, gpu int // CPU and GPU duty in percent, RAM in MiB. Zero disables a test.
	duration      time.Duration
	link          *network.Link
	workers       []workload
	fill          []workload
}

type Session struct {
	active                                        atomic.Pointer[time.Time]
	heartbeat                                     atomic.Int64
	started                                       time.Time
	pinned                                        atomic.Int32
	lastWork                                      []atomic.Int64
	recentCPU                                     atomic.Int32
	lastReport                                    atomic.Int64
	stop                                          context.CancelFunc
	done                                          chan error
	verified, checked, dispatch, written, touched atomic.Uint64
	traffic                                       network.Counters
}

type workload func(context.Context, *Session, int) error

func newSession(threads int) *Session {
	return &Session{started: time.Now(), lastWork: make([]atomic.Int64, threads)}
}

func launch(c config, ram, gpu workload) *Session {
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
			if err := s.waitFill(ctx, uint64(c.ram)*settings.MiB); err != nil {
				cancel(err)
				return
			}
		}
		if c.link != nil {
			if err := c.link.AwaitReady(ctx); err != nil {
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
			start(load, func(ctx context.Context, s *Session, _ int) error { return c.link.Transfer(ctx, &s.traffic) }, c.link.Mbps)
		}
		<-load.Done()
	}()
	return s
}

func (s *Session) waitFill(ctx context.Context, target uint64) error {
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

func (s *Session) Beat() { s.heartbeat.Store(int64(time.Since(s.started))) }
func (s *Session) watchUI(ctx context.Context, cancel context.CancelCauseFunc, limit time.Duration) {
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
