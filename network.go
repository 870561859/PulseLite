package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/netip"
	"strconv"
	"time"
)

const port = 47531

type nic struct {
	index int
	name  string
	addr  netip.Prefix
}

func interfaces() []nic {
	var list []nic
	all, _ := net.Interfaces()
	for _, dev := range all {
		if dev.Flags&net.FlagUp == 0 || dev.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := dev.Addrs()
		for _, ip := range addresses {
			prefix, err := netip.ParsePrefix(ip.String())
			if err == nil && prefix.Addr().Is4() && prefix.Addr().IsPrivate() {
				list = append(list, nic{dev.Index, dev.Name, prefix})
			}
		}
	}
	return list
}
func (n nic) allowed(a netip.Addr) bool {
	return a.Is4() && a.IsPrivate() && a != n.addr.Addr() && n.addr.Contains(a)
}

type plan struct {
	local         nic
	host          bool
	remote, code  string
	mbps, seconds int
}
type link struct {
	net.Conn
	mbps, seconds int
}
type connected struct {
	pair *link
	err  error
}

func pairingCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%08d", n.Int64()), nil
}

func (p plan) validate() error {
	if !p.local.addr.IsValid() {
		return fmt.Errorf("未找到可用的局域网 IPv4 网卡")
	}
	if !p.host {
		ip, err := netip.ParseAddr(p.remote)
		if err != nil || !p.local.allowed(ip) {
			return fmt.Errorf("请输入同一局域网内另一台电脑的私有 IPv4 地址")
		}
	}
	if _, err := strconv.ParseUint(p.code, 10, 32); err != nil || len(p.code) != 8 {
		return fmt.Errorf("请输入等待端的 8 位配对码")
	}
	if p.mbps < 1 || p.mbps > 100000 || p.seconds < 1 || p.seconds > 86400 {
		return fmt.Errorf("速率或时长无效")
	}
	return nil
}

func (p plan) connect(ctx context.Context) (*link, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	address := net.JoinHostPort(p.local.addr.Addr().String(), strconv.Itoa(port))
	var c net.Conn
	var err error
	if p.host {
		listener, e := new(net.ListenConfig).Listen(ctx, "tcp4", address)
		if e != nil {
			return nil, fmt.Errorf("无法监听本机 TCP %d，检查网卡或端口占用", port)
		}
		stop := context.AfterFunc(ctx, func() { listener.Close() })
		c, err = listener.Accept()
		stop()
		listener.Close()
		if err == nil && !p.local.allowed(c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()) {
			c.Close()
			return nil, errors.New("连接来自其他网段，已拒绝")
		}
	} else {
		dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: p.local.addr.Addr().AsSlice()}, Timeout: 6 * time.Second}
		c, err = dialer.DialContext(ctx, "tcp4", net.JoinHostPort(p.remote, strconv.Itoa(port)))
	}
	if err != nil {
		return nil, fmt.Errorf("连接未建立，请确认对端已等待配对，且允许 TCP %d", port)
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	pair, err := p.handshake(c)
	if !stop() || err != nil {
		c.Close()
		return nil, errors.New("配对失败，请核对两台电脑的配对码后重试")
	}
	return pair, nil
}

// Exchange independent challenges. No bulk transfer is started until both
// peers prove they know the code and agree on the lower limits.
func (p plan) handshake(c net.Conn) (*link, error) {
	c.SetDeadline(time.Now().Add(5 * time.Second))
	var local, remote [28]byte
	copy(local[:], "PLN2")
	rand.Read(local[4:20])
	binary.BigEndian.PutUint32(local[20:], uint32(p.mbps))
	binary.BigEndian.PutUint32(local[24:], uint32(p.seconds))
	exchange := func(write, read []byte, first bool) error {
		if first {
			if _, err := c.Write(write); err != nil {
				return err
			}
		}
		if _, err := io.ReadFull(c, read); err != nil {
			return err
		}
		if !first {
			_, err := c.Write(write)
			return err
		}
		return nil
	}
	if err := exchange(local[:], remote[:], p.host); err != nil {
		return nil, err
	}
	rate, sec := int(binary.BigEndian.Uint32(remote[20:])), int(binary.BigEndian.Uint32(remote[24:]))
	if string(remote[:4]) != "PLN2" || rate < 1 || rate > 100000 || sec < 1 || sec > 86400 {
		return nil, errors.New("参数错误")
	}
	proof := func(a, b [28]byte, host bool) []byte {
		mac := hmac.New(sha256.New, []byte(p.code))
		mac.Write([]byte(strconv.FormatBool(host)))
		mac.Write(a[:])
		mac.Write(b[:])
		return mac.Sum(nil)
	}
	expected := proof(remote, local, !p.host)
	got := make([]byte, len(expected))
	if err := exchange(proof(local, remote, p.host), got, !p.host); err != nil {
		return nil, err
	}
	if !hmac.Equal(expected, got) {
		return nil, errors.New("配对码错误")
	}
	c.SetDeadline(time.Time{})
	return &link{c, min(rate, p.mbps), min(sec, p.seconds)}, nil
}

// One full-duplex TCP connection. The sender paces bounded chunks and
// discards missed time slots instead of catching up in a large burst.
func (l *link) transfer(ctx context.Context, s *session, rate int) error {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	done := make(chan error, 2)
	go func() {
		buf := make([]byte, 128*1024)
		for {
			n, err := l.Read(buf)
			s.received.Add(uint64(n))
			if err != nil {
				done <- err
				return
			}
		}
	}()
	go func() {
		perSec := rate * 125000
		buf := make([]byte, min(256*1024, perSec/100))
		rand.Read(buf)
		next := time.Now()
		for ctx.Err() == nil {
			n, err := l.Write(buf)
			s.sent.Add(uint64(n))
			if err != nil {
				done <- err
				return
			}
			next = next.Add(time.Second * time.Duration(n) / time.Duration(perSec))
			if time.Until(next) > time.Millisecond {
				rest(ctx, time.Until(next))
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
func (l *link) awaitReady(ctx context.Context) error {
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
