package network

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

type Counters struct{ Sent, Received atomic.Uint64 }

// One full-duplex TCP connection. The sender paces bounded chunks and
// discards missed time slots instead of catching up in a large burst.
func (l *Link) Transfer(ctx context.Context, s *Counters) error {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	done := make(chan error, 2)
	go func() {
		buf := make([]byte, 128*1024)
		for {
			n, err := l.Read(buf)
			s.Received.Add(uint64(n))
			if err != nil {
				done <- err
				return
			}
		}
	}()
	go func() {
		perSec := l.Mbps * 125000
		buf := make([]byte, min(256*1024, perSec/100))
		rand.Read(buf)
		next := time.Now()
		for ctx.Err() == nil {
			n, err := l.Write(buf)
			s.Sent.Add(uint64(n))
			if err != nil {
				done <- err
				return
			}
			next = next.Add(time.Second * time.Duration(n) / time.Duration(perSec))
			if time.Until(next) > time.Millisecond {
				timer := time.NewTimer(time.Until(next))
				select {
				case <-ctx.Done():
					timer.Stop()
				case <-timer.C:
				}
			}
			if time.Since(next) > 10*time.Millisecond {
				next = time.Now()
			}
		}
		done <- nil
	}()
	<-done
	l.Close()
	<-done
	if ctx.Err() == nil {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 500*time.Millisecond {
			return errors.New("对端已停止或网络中断，已结束本轮压测")
		}
		// The two READY messages can arrive slightly apart. If the peer
		// finished first, keep the other local loads until our deadline.
		<-ctx.Done()
	}
	return nil
}

// Both peers must finish their local RAM phase before either starts bulk
// network traffic. PLN2 prevents older peers treating READY as test data.
func (l *Link) AwaitReady(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	l.SetDeadline(time.Now().Add(30 * time.Minute))
	if _, err := io.WriteString(l, "READY"); err != nil {
		return fmt.Errorf("网卡配对已中断，未启动满载阶段")
	}
	var ack [5]byte
	if _, err := io.ReadFull(l, ack[:]); err != nil || string(ack[:]) != "READY" {
		return fmt.Errorf("对端未就绪或连接已中断，未启动满载阶段")
	}
	return l.SetDeadline(time.Time{})
}
