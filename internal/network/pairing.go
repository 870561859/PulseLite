// Package network pairs two LAN peers and measures bidirectional TCP throughput.
package network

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

type NIC struct {
	Index int
	Name  string
	Addr  netip.Prefix
}

func Interfaces() []NIC {
	var list []NIC
	all, _ := net.Interfaces()
	for _, dev := range all {
		if dev.Flags&net.FlagUp == 0 || dev.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := dev.Addrs()
		for _, ip := range addresses {
			prefix, err := netip.ParsePrefix(ip.String())
			if err == nil && prefix.Addr().Is4() && prefix.Addr().IsPrivate() {
				list = append(list, NIC{dev.Index, dev.Name, prefix})
			}
		}
	}
	return list
}

func (n NIC) allowed(a netip.Addr) bool {
	return a.Is4() && a.IsPrivate() && a != n.Addr.Addr() && n.Addr.Contains(a)
}

type Plan struct {
	Local         NIC
	Host          bool
	Remote, Code  string
	Mbps, Seconds int
}

type Link struct {
	net.Conn
	Mbps, Seconds int
}

func PairingCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%08d", n.Int64()), nil
}

func (p Plan) Validate() error {
	if !p.Local.Addr.IsValid() {
		return fmt.Errorf("未找到可用的局域网 IPv4 网卡")
	}
	if !p.Host {
		ip, err := netip.ParseAddr(p.Remote)
		if err != nil || !p.Local.allowed(ip) {
			return fmt.Errorf("请输入同一局域网内另一台电脑的私有 IPv4 地址")
		}
	}
	if _, err := strconv.ParseUint(p.Code, 10, 32); err != nil || len(p.Code) != 8 {
		return fmt.Errorf("请输入等待端的 8 位配对码")
	}
	if p.Mbps < 1 || p.Mbps > 100000 || p.Seconds < 1 || p.Seconds > 86400 {
		return fmt.Errorf("速率或时长无效")
	}
	return nil
}

func (p Plan) Connect(ctx context.Context) (*Link, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	address := net.JoinHostPort(p.Local.Addr.Addr().String(), strconv.Itoa(port))
	var c net.Conn
	var err error
	if p.Host {
		listener, e := new(net.ListenConfig).Listen(ctx, "tcp4", address)
		if e != nil {
			return nil, fmt.Errorf("无法监听本机 TCP %d，检查网卡或端口占用", port)
		}
		stop := context.AfterFunc(ctx, func() { listener.Close() })
		c, err = listener.Accept()
		stop()
		listener.Close()
		if err == nil && !p.Local.allowed(c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()) {
			c.Close()
			return nil, errors.New("连接来自其他网段，已拒绝")
		}
	} else {
		dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: p.Local.Addr.Addr().AsSlice()}, Timeout: 6 * time.Second}
		c, err = dialer.DialContext(ctx, "tcp4", net.JoinHostPort(p.Remote, strconv.Itoa(port)))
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
func (p Plan) handshake(c net.Conn) (*Link, error) {
	c.SetDeadline(time.Now().Add(5 * time.Second))
	var local, remote [28]byte
	copy(local[:], "PLN2")
	rand.Read(local[4:20])
	binary.BigEndian.PutUint32(local[20:], uint32(p.Mbps))
	binary.BigEndian.PutUint32(local[24:], uint32(p.Seconds))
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
	if err := exchange(local[:], remote[:], p.Host); err != nil {
		return nil, err
	}
	rate, sec := int(binary.BigEndian.Uint32(remote[20:])), int(binary.BigEndian.Uint32(remote[24:]))
	if string(remote[:4]) != "PLN2" || rate < 1 || rate > 100000 || sec < 1 || sec > 86400 {
		return nil, errors.New("参数错误")
	}
	proof := func(a, b [28]byte, host bool) []byte {
		mac := hmac.New(sha256.New, []byte(p.Code))
		mac.Write([]byte(strconv.FormatBool(host)))
		mac.Write(a[:])
		mac.Write(b[:])
		return mac.Sum(nil)
	}
	expected := proof(remote, local, !p.Host)
	got := make([]byte, len(expected))
	if err := exchange(proof(local, remote, p.Host), got, !p.Host); err != nil {
		return nil, err
	}
	if !hmac.Equal(expected, got) {
		return nil, errors.New("配对码错误")
	}
	c.SetDeadline(time.Time{})
	return &Link{c, min(rate, p.Mbps), min(sec, p.Seconds)}, nil
}
