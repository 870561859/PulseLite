package network

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

type connected struct {
	pair *Link
	err  error
}

func TestScope(t *testing.T) {
	n := NIC{Addr: netip.MustParsePrefix("192.168.10.10/24")}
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
		a := Plan{Host: true, Code: "09876543", Seconds: 30, Mbps: 10}
		b := Plan{Code: a.Code, Seconds: 60, Mbps: 20}
		if wrong {
			b.Code = "12345678"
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
		if peer.err != nil || e != nil || pair.Mbps != 10 || pair.Seconds != 30 {
			t.Fatal(peer.err, e, pair)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
		sa, sb := new(Counters), new(Counters)
		done := make(chan error, 2)
		go func() { done <- peer.pair.Transfer(ctx, sa) }()
		go func() { done <- pair.Transfer(ctx, sb) }()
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
		for _, s := range []*Counters{sa, sb} {
			if s.Sent.Load() == 0 || s.Received.Load() == 0 || s.Sent.Load() > 550000 {
				t.Fatal("invalid TCP stats", s.Sent.Load(), s.Received.Load())
			}
		}
	}
}
