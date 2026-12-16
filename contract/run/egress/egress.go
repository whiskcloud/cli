package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"

	"github.com/whisk-run/contract/run/runhttp"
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

func (p Policy) Transport(responseHeader time.Duration) *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           p.DialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: responseHeader,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

func (p Policy) Client(timeout time.Duration) *http.Client {
	c := runhttp.ClientWith(timeout, p.Transport(timeout))
	c.CheckRedirect = NoRedirects
	return c
}

func Resolve(ctx context.Context, r *net.Resolver, entries ...string) ([]netip.AddrPort, error) {
	var out []netip.AddrPort
	var errs []error
	for _, e := range entries {
		host, port, err := net.SplitHostPort(e)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		pn, err := strconv.ParseUint(port, 10, 16)
		if err != nil || pn == 0 {
			errs = append(errs, errors.New("egress: "+e+" has no port"))
			continue
		}
		if a, err := netip.ParseAddr(host); err == nil {
			out = append(out, netip.AddrPortFrom(a.Unmap(), uint16(pn)))
			continue
		}
		addrs, err := r.LookupNetIP(ctx, "ip", host)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, a := range addrs {
			out = append(out, netip.AddrPortFrom(a.Unmap(), uint16(pn)))
		}
	}
	return out, errors.Join(errs...)
}

func Client(timeout time.Duration) *http.Client { return Policy{}.Client(timeout) }

func NoRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

var notPublic = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16",
	"3fff::/20", "5f00::/16",
)

var globalUnicast = netip.MustParsePrefix("2000::/3")

func prefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func Public(a netip.Addr) bool {
	if !a.IsValid() || a.Zone() != "" {
		return false
	}
	a = a.Unmap()
	if a.Is6() && !globalUnicast.Contains(a) {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

func PublicIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	return ok && Public(a)
}
