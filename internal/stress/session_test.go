package stress

import (
	"context"
	"errors"
	"net"
	"runtime"
	"testing"
	"time"

	"pulselite/internal/network"
	"pulselite/internal/settings"
)

func TestLifecycle(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	for _, mode := range []string{"timeout", "cancel", "failure"} {
		c := config{cpu: 25, duration: 120 * time.Millisecond}
		if mode != "timeout" {
			c.duration = time.Minute
		}
		if mode == "failure" {
			c.gpu = 30
		}
		s := launch(c, nil, func(context.Context, *Session, int) error { return errors.New("gpu unavailable") })
		if mode == "cancel" {
			s.stop()
		}
		select {
		case err := <-s.done:
			if (err != nil) != (mode == "failure") {
				t.Fatal(mode, err)
			}
			if mode == "timeout" && time.Since(s.started) < c.duration {
				t.Fatal("premature timeout")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("worker didn't stop", mode)
		}
	}
}

func TestMemoryBeforeCPU(t *testing.T) {
	release := make(chan struct{})
	phase := make(chan struct{})
	started := make(chan struct{}, 1)
	cpu := func(ctx context.Context, s *Session, _ int) error {
		if s.written.Load() != 64*settings.MiB || s.active.Load() == nil {
			return errors.New("premature CPU startup")
		}
		started <- struct{}{}
		<-ctx.Done()
		return nil
	}
	ram := func(ctx context.Context, s *Session, _ int) error {
		s.touched.Store(64 * settings.MiB)
		s.written.Store(48 * settings.MiB)
		close(phase)
		select {
		case <-ctx.Done():
			return nil
		case <-release:
		}
		s.written.Store(64 * settings.MiB)
		<-ctx.Done()
		return nil
	}
	const duration = 120 * time.Millisecond
	s := launch(config{cpu: 100, ram: 64, cpuJob: cpu, duration: duration}, ram, nil)
	defer s.stop()
	<-phase
	select {
	case <-started:
		t.Fatal("CPU was active during fill")
	case err := <-s.done:
		t.Fatal("countdown included fill", err)
	case <-time.After(duration + 50*time.Millisecond):
	}
	if s.active.Load() != nil {
		t.Fatal("touching pages counted as full write")
	}
	close(release)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("CPU did not start")
	}
	if err := <-s.done; err != nil || time.Since(*s.active.Load()) < duration {
		t.Fatal("premature termination", err)
	}
}

func TestInterruptedFill(t *testing.T) {
	for _, mode := range []string{"cancel", "allocation", "ui timeout"} {
		cpuStarted := make(chan struct{}, 1)
		ramReady := make(chan struct{})
		cpu := func(ctx context.Context, _ *Session, _ int) error { cpuStarted <- struct{}{}; return nil }
		ram := func(ctx context.Context, s *Session, _ int) error {
			close(ramReady)
			if mode == "allocation" {
				return errors.New("no headroom")
			}
			<-ctx.Done()
			return nil
		}
		s := launch(config{cpu: 100, cpuJob: cpu, ram: 128, watchdog: 100 * time.Millisecond, duration: time.Minute}, ram, nil)
		<-ramReady
		if mode == "cancel" {
			s.stop()
		}
		select {
		case err := <-s.done:
			if (err == nil) != (mode == "cancel") || len(cpuStarted) > 0 || s.active.Load() != nil {
				t.Fatal(mode, err)
			}
		case <-time.After(2 * time.Second):
			s.stop()
			t.Fatal("timeout", mode)
		}
	}
}

func TestPairedReadiness(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.Dial("tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	peer, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	a := launch(config{duration: 250 * time.Millisecond, link: &network.Link{Conn: c, Mbps: 1, Seconds: 1}}, nil, nil)
	defer a.stop()
	time.Sleep(310 * time.Millisecond)
	if a.active.Load() != nil || a.Snapshot().Sent > 0 {
		t.Fatal("started without peer")
	}
	b := launch(config{duration: 250 * time.Millisecond, link: &network.Link{Conn: peer, Mbps: 1, Seconds: 1}}, nil, nil)
	defer b.stop()
	for _, s := range []*Session{a, b} {
		select {
		case err := <-s.done:
			if err != nil || s.Snapshot().Sent == 0 || s.Snapshot().Received == 0 {
				t.Fatal("incomplete duplex", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timeout")
		}
	}
}

func TestSessionSnapshot(t *testing.T) {
	ram := func(ctx context.Context, s *Session, amount int) error {
		s.touched.Store(uint64(amount) * settings.MiB)
		s.written.Store(uint64(amount) * settings.MiB)
		<-ctx.Done()
		return nil
	}
	ready := make(chan struct{})
	cpu := func(ctx context.Context, s *Session, _ int) error {
		s.pinned.Store(12)
		s.recentCPU.Store(11)
		s.lastReport.Store(int64(time.Since(s.started)))
		close(ready)
		<-ctx.Done()
		return nil
	}
	s := launch(config{ram: 64, cpu: 90, cpuJob: cpu, duration: time.Minute}, ram, nil)
	defer s.Stop()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("CPU did not start")
	}
	status := s.Snapshot()
	if status.ActiveAt.Before(s.StartedAt()) || status.Written != 64*settings.MiB || status.Touched != status.Written || status.Bound != 12 || status.Working != 11 {
		t.Fatal("incomplete session snapshot", status)
	}
	s.Stop()
	select {
	case err := <-s.Done():
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop timed out")
	}
}
