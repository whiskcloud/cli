//purity:shell

package runhttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"syscall"
	"time"
)

func DialSocket(path string, attempt time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialSocket(ctx, net.Dialer{Timeout: attempt}, path, 0, nil)
	}
}

func dialSocket(ctx context.Context, d net.Dialer, path string, attempt int, missed error) (net.Conn, error) {
	c, err := d.DialContext(ctx, "unix", path)
	step := nextDial(c, err, missed, ended(ctx, err), notYetServed(err))
	if !step.retry {
		return step.conn, step.err
	}
	select {
	case <-ctx.Done():
		return nil, step.err
	case <-time.After(socketWait(SocketWaits, attempt)):
	}
	return dialSocket(ctx, d, path, attempt+1, step.missed)
}

func StreamClient(firstByte time.Duration) *http.Client {
	t := base()
	t.ResponseHeaderTimeout = firstByte
	return &http.Client{Transport: t}
}

func StreamClientWith(firstByte time.Duration, t *http.Transport) *http.Client {
	own := t.Clone()
	own.ResponseHeaderTimeout = firstByte
	return &http.Client{Transport: own}
}

func Transport() *http.Transport { return base() }

func ended(ctx context.Context, err error) bool {
	var ne net.Error
	return ctx.Err() != nil || errors.As(err, &ne) && ne.Timeout()
}

func notYetServed(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}

func base() *http.Transport {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return fallback()
}

func fallback() *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}
