package netx

import (
	"io"
	"log/slog"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestLocal(t *testing.T) {
	for _, a := range []string{"127.0.0.1", "192.168.1.5", "10.0.0.1", "172.31.255.1", "169.254.3.4", "::1", "fe80::1", "fd00::1", "::ffff:192.168.1.5"} {
		if !Local(netip.MustParseAddr(a)) {
			t.Errorf("%s refusée", a)
		}
	}
	for _, a := range []string{"8.8.8.8", "100.64.0.1", "172.32.0.1", "192.169.0.1", "2a01:e0a::1", "::ffff:8.8.8.8", "0.0.0.0", "224.0.0.251"} {
		if Local(netip.MustParseAddr(a)) {
			t.Errorf("%s acceptée", a)
		}
	}
}

type fakeConn struct {
	net.Conn
	from   string
	closed bool
}

func (c *fakeConn) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(c.from))
}
func (c *fakeConn) Close() error { c.closed = true; return nil }

type fakeListener struct{ conns []net.Conn }

func (l *fakeListener) Accept() (net.Conn, error) {
	if len(l.conns) == 0 {
		return nil, io.EOF
	}
	c := l.conns[0]
	l.conns = l.conns[1:]
	return c, nil
}
func (l *fakeListener) Close() error   { return nil }
func (l *fakeListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestAdressePubliqueRefusee(t *testing.T) {
	public, tail, home := &fakeConn{from: "203.0.113.7:5000"}, &fakeConn{from: "100.98.1.2:5000"}, &fakeConn{from: "192.168.1.9:5000"}
	l := &Listener{&fakeListener{[]net.Conn{public, tail, home}}, slog.New(slog.DiscardHandler)}
	c, err := l.Accept()
	if err != nil || c != home {
		t.Fatalf("%v %v", c, err)
	}
	if !public.closed || !tail.closed || home.closed {
		t.Fatal("mauvaise connexion coupée")
	}
	if _, err := l.Accept(); err != io.EOF {
		t.Fatal(err)
	}
}

func TestCartesVirtuelles(t *testing.T) {
	for _, n := range []string{"docker0", "br-12ab", "tailscale0", "vEthernet (WSL)", "VirtualBox Host-Only Network", "utun3"} {
		if !virtual(n) {
			t.Errorf("%s gardée", n)
		}
	}
	for _, n := range []string{"enp6s0", "wlp7s0", "eth0", "Wi-Fi", "Ethernet", "en0"} {
		if virtual(n) {
			t.Errorf("%s écartée", n)
		}
	}
}

func TestSurveillanceDesAdressesSArrete(t *testing.T) {
	stop := watchAddrs(func() {})
	time.Sleep(20 * time.Millisecond)
	stop()
}
