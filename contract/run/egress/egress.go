package egress

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"

	"github.com/whisk-run/contract/over"
)

type Policy struct {
	Allow []netip.AddrPort
}

var ErrRefused = errors.New("egress refused")

type RefusedError struct{ Addr netip.AddrPort }

func (e *RefusedError) Error() string { return "the address is not on the public internet" }

func (e *RefusedError) Unwrap() error { return ErrRefused }

func (p Policy) Allowed(a netip.AddrPort) bool {
	if Public(a.Addr()) {
		return true
	}
	for _, x := range p.Allow {
		if x.Addr().Unmap() == a.Addr().Unmap() && x.Port() == a.Port() {
			return true
		}
	}
	return false
}

func (p Policy) control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !p.Allowed(ap) {
		return &RefusedError{Addr: ap}
	}
	return nil
}

func refusalOf(err error) error {
	var re *RefusedError
	if errors.As(err, &re) {
		return re
	}
	return err
}

func (p Policy) Dialer() *net.Dialer {
	return &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second, Control: p.control}
}

func NoRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

var notPublic = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16",
	"3fff::/20", "5f00::/16",
)

var globalUnicast = netip.MustParsePrefix("2000::/3")

func splitEntry(entry string) (string, uint16, error) {
	host, port, err := net.SplitHostPort(entry)
	if err != nil {
		return "", 0, err
	}
	pn, err := strconv.ParseUint(port, 10, 16)
	if err != nil || pn == 0 {
		return "", 0, errors.New("egress: " + entry + " has no port")
	}
	return host, uint16(pn), nil
}

func prefixes(ss ...string) []netip.Prefix {
	return over.Map(ss, netip.MustParsePrefix)
}

func Public(a netip.Addr) bool {
	if !a.IsValid() || a.Zone() != "" {
		return false
	}
	unmapped := a.Unmap()
	if unmapped.Is6() && !globalUnicast.Contains(unmapped) {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(unmapped) {
			return false
		}
	}
	return true
}

func PublicIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	return ok && Public(a)
}
