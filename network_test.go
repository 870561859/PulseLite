package main

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestOptions(t *testing.T) {
	for k, want := range map[string]int{"1T": 1048576, "1024": 1048576, "64M": 64, "0.5G": 512, "1.5T": 0, "65M": 0, "1e30": 0, "-1": 0} {
		if v, _ := parseRAM(k); v != want {
			t.Errorf("memory %s got %d", k, v)
		}
	}
	for k, want := range map[string]int{"90": 90, "12:10": 730, "1h30m": 5400, "24:00:00": 86400, "0": 0, "25h": 0, "2:61": 0, "30s": 30} {
		if v, _ := parseTime(k); v != want {
			t.Errorf("duration %s got %d", k, v)
		}
	}
	for _, tc := range []struct {
		total, free, commit uint64
		want                int
	}{
		{1024, 1024, 1024, 1020 * 1024}, {2048, 1500, 1500, maxMiB}, {1024, 800, 128, 124 * 1024}, {32, 30, 30, 29 * 1024},
	} {
		m := memory{tc.total << 30, tc.free << 30, tc.commit << 30}
		if got := m.limit(); got != tc.want {
			t.Errorf("limit %v got %d", tc, got)
		}
	}
}
func TestScope(t *testing.T) {
	n := nic{addr: netip.MustParsePrefix("192.168.10.10/24")}
	for _, ip := range []string{"192.168.10.10", "192.168.11.20", "127.0.0.1", "8.8.8.8"} {
		if n.allowed(netip.MustParseAddr(ip)) {
			t.Fatal(ip)
		}
	}
	if !n.allowed(netip.MustParseAddr("192.168.10.20")) {
		t.Fatal("missing peer")
	}
}
func TestPairedTransfer(t *testing.T) {
	for _, wrong := range []bool{true, false} {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		result := make(chan connected, 1)
		a := plan{host: true, code: "09876543", seconds: 30, mbps: 10}
		b := plan{code: a.code, seconds: 60, mbps: 20}
		if wrong {
			b.code = "12345678"
		}
		go func() {
			c, e := ln.Accept()
			if e != nil {
				result <- connected{nil, e}
				return
			}
			pair, e := a.handshake(c)
			if e != nil {
				c.Close()
			}
			result <- connected{pair, e}
		}()
		c, e := net.Dial("tcp4", ln.Addr().String())
		if e != nil {
			t.Fatal(e)
		}
		defer c.Close()
		pair, e := b.handshake(c)
		peer := <-result
		if wrong {
			if peer.err == nil || e == nil {
				t.Fatal("mismatched pairing accepted")
			}
			continue
		}
		if peer.err != nil || e != nil || pair.mbps != 10 || pair.seconds != 30 {
			t.Fatal(peer.err, e, pair)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
		sa, sb := new(session), new(session)
		done := make(chan error, 2)
		go func() { done <- peer.pair.transfer(ctx, sa, peer.pair.mbps) }()
		go func() { done <- pair.transfer(ctx, sb, pair.mbps) }()
		for i := 0; i < 2; i++ {
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("connection did not stop")
			}
		}
		cancel()
		for _, s := range []*session{sa, sb} {
			if s.sent.Load() == 0 || s.received.Load() == 0 || s.sent.Load() > 550000 {
				t.Fatal("invalid TCP stats", s.sent.Load(), s.received.Load())
			}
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
	a := launch(config{duration: 250 * time.Millisecond, link: &link{c, 1, 1}}, nil, nil)
	defer a.stop()
	time.Sleep(310 * time.Millisecond)
	if a.active.Load() != nil || a.sent.Load() > 0 {
		t.Fatal("started without peer")
	}
	b := launch(config{duration: 250 * time.Millisecond, link: &link{peer, 1, 1}}, nil, nil)
	defer b.stop()
	for _, s := range []*session{a, b} {
		select {
		case err := <-s.done:
			if err != nil || s.sent.Load() == 0 || s.received.Load() == 0 {
				t.Fatal("incomplete duplex", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timeout")
		}
	}
}
