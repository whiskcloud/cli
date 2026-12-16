package egress

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"
)

func TestPublic(t *testing.T) {
	for _, c := range []struct {
		addr string
		want bool
	}{
		{"1.1.1.1", true},
		{"8.8.8.8", true},
		{"95.217.38.236", true},
		{"2606:4700:4700::1111", true},
		{"10.97.0.1", false},
		{"10.99.0.1", false},
		{"127.0.0.1", false},
		{"127.1.2.3", false},
		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"169.254.169.254", false},
		{"172.16.0.1", false},
		{"192.168.1.1", false},
		{"100.64.0.1", false},
		{"198.18.0.1", false},
		{"192.0.2.1", false},
		{"224.0.0.1", false},
		{"255.255.255.255", false},
		{"::", false},
		{"::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:10.97.0.1", false},
		{"::ffff:1.1.1.1", true},
		{"::10.0.0.1", false},
		{"64:ff9b::a00:1", false},
		{"2002:a00:1::", false},
		{"2001::1", false},
		{"2001:db8::1", false},
		{"fc00::1", false},
		{"fd12:3456::1", false},
		{"fe80::1", false},
		{"fec0::1", false},
		{"ff02::1", false},
	} {
		if got := Public(netip.MustParseAddr(c.addr)); got != c.want {
			t.Errorf("Public(%s) = %v, want %v", c.addr, got, c.want)
		}
	}
	if Public(netip.MustParseAddr("fe80::1%eth0")) || Public(netip.Addr{}) {
		t.Error("a zoned or invalid address is not public")
	}
}

func TestAllowed(t *testing.T) {
	p := Policy{Allow: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9100")}}
	for _, c := range []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:9100", true},
		{"[::ffff:127.0.0.1]:9100", true},
		{"127.0.0.1:9101", false},
		{"127.0.0.1:2019", false},
		{"10.97.0.1:8080", false},
		{"1.1.1.1:443", true},
	} {
		if got := p.Allowed(netip.MustParseAddrPort(c.addr)); got != c.want {
			t.Errorf("Allowed(%s) = %v, want %v", c.addr, got, c.want)
		}
	}
}

func TestControl(t *testing.T) {
	p := Policy{Allow: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9100")}}
	for _, c := range []struct {
		name    string
		address string
		refused bool
	}{
		{"a public address", "1.1.1.1:443", false},
		{"loopback", "127.0.0.1:80", true},
		{"private", "10.97.0.1:8080", true},
		{"metadata", "169.254.169.254:80", true},
		{"allowed loopback", "127.0.0.1:9100", false},
		{"allowed address, other port", "127.0.0.1:9101", true},
		{"not an address", "localhost:80", true},
		{"no port", "1.1.1.1", true},
	} {
		err := p.control("tcp", c.address, nil)
		if (err != nil) != c.refused {
			t.Errorf("%s: control = %v, want refused %v", c.name, err, c.refused)
			continue
		}
		if !c.refused {
			continue
		}
		var re *RefusedError
		if !errors.Is(err, ErrRefused) || !errors.As(err, &re) || re.Error() != "the address is not on the public internet" {
			t.Errorf("%s: refusal is %v, want ErrRefused with the fixed sentence", c.name, err)
		}
	}
}

func TestRefusalOf(t *testing.T) {
	re := &RefusedError{Addr: netip.MustParseAddrPort("127.0.0.1:80")}
	other := errors.New("connection reset")
	for _, c := range []struct {
		name string
		err  error
		want error
	}{
		{"no error", nil, nil},
		{"another failure", other, other},
		{"a bare refusal", re, re},
		{"a refusal inside a net.OpError", &net.OpError{Op: "dial", Net: "tcp", Err: re}, re},
	} {
		if got := refusalOf(c.err); !errors.Is(got, c.want) {
			t.Errorf("%s: refusalOf = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestNoRedirects(t *testing.T) {
	if err := NoRedirects(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Errorf("NoRedirects = %v, want http.ErrUseLastResponse", err)
	}
}
