package runhttp

import (
	"net"
	"net/http"
	"time"

	"github.com/whisk-run/contract/retry"
)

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

func RetryStatus(code int) bool {
	return retry.Unreached(code)
}

var SocketWaits = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, 500 * time.Millisecond}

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
