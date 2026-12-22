//purity:shell

package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run/runhttp"
)

func (p Policy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := p.Dialer().DialContext(ctx, network, address)
	return c, refusalOf(err)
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

func Client(timeout time.Duration) *http.Client { return Policy{}.Client(timeout) }

func Resolve(ctx context.Context, r *net.Resolver, entries ...string) ([]netip.AddrPort, error) {
	answers := over.Map(entries, func(entry string) answer {
		addrs, err := resolveEntry(ctx, r, entry)
		return answer{addrs, err}
	})
	found := over.Flat(answers, func(a answer) []netip.AddrPort { return a.addrs })
	return found, errors.Join(over.Map(answers, func(a answer) error { return a.err })...)
}

type answer struct {
	addrs []netip.AddrPort
	err   error
}

func resolveEntry(ctx context.Context, r *net.Resolver, entry string) ([]netip.AddrPort, error) {
	host, port, err := splitEntry(entry)
	if err != nil {
		return nil, err
	}
	a, hostname := netip.ParseAddr(host)
	if hostname == nil {
		return []netip.AddrPort{netip.AddrPortFrom(a.Unmap(), port)}, nil
	}
	addrs, err := r.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	return over.Map(addrs, func(a netip.Addr) netip.AddrPort { return netip.AddrPortFrom(a.Unmap(), port) }), nil
}
