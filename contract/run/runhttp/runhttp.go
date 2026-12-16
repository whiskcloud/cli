package runhttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"syscall"
	"time"
)

var fallback = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          100,
	MaxIdleConnsPerHost:   10,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: time.Second,
}

func base() *http.Transport {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return fallback.Clone()
}

func Client(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		panic("runhttp.Client: a call needs a deadline")
	}
	return &http.Client{Timeout: timeout}
}

func ClientWith(timeout time.Duration, rt http.RoundTripper) *http.Client {
	if timeout <= 0 {
		panic("runhttp.ClientWith: a call needs a deadline")
	}
	return &http.Client{Timeout: timeout, Transport: rt}
}

func StreamClient(firstByte time.Duration) *http.Client {
	t := base()
	t.ResponseHeaderTimeout = firstByte
	return &http.Client{Transport: t}
}

func StreamClientWith(firstByte time.Duration, t *http.Transport) *http.Client {
	t = t.Clone()
	t.ResponseHeaderTimeout = firstByte
	return &http.Client{Transport: t}
}

func Transport() *http.Transport { return base() }

func RetryStatus(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

var SocketWaits = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, 500 * time.Millisecond}

func ended(ctx context.Context, err error) bool {
	var ne net.Error
	return ctx.Err() != nil || errors.As(err, &ne) && ne.Timeout()
}

type dialStep struct {
	conn   net.Conn
	err    error
	retry  bool
	missed error
}

func nextDial(c net.Conn, err, missed error, over, absent bool) dialStep {
	if err != nil && missed != nil && over {
		return dialStep{err: missed, missed: missed}
	}
	if err == nil || !absent {
		return dialStep{conn: c, err: err, missed: missed}
	}
	return dialStep{err: err, retry: true, missed: err}
}

func socketWait(waits []time.Duration, i int) time.Duration {
	return waits[min(i, len(waits)-1)]
}

func notYetServed(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}
