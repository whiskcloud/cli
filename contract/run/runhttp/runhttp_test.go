package runhttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestClientNeedsADeadline(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("a client with no deadline was made")
		}
	}()
	Client(0)
}

func TestClientsCarryTheirDeadline(t *testing.T) {
	if got := Client(50 * time.Millisecond).Timeout; got != 50*time.Millisecond {
		t.Errorf("Client timeout = %v", got)
	}
	if got := ClientWith(time.Second, Transport()).Timeout; got != time.Second {
		t.Errorf("ClientWith timeout = %v", got)
	}
	if got := StreamClient(2 * time.Second).Transport.(*http.Transport).ResponseHeaderTimeout; got != 2*time.Second {
		t.Errorf("StreamClient first byte = %v", got)
	}
}

func TestTransportClonesTheDefault(t *testing.T) {
	saved := http.DefaultTransport
	defer func() { http.DefaultTransport = saved }()
	custom := &http.Transport{MaxIdleConns: 7}
	http.DefaultTransport = custom
	got := Transport()
	if got == custom || got.MaxIdleConns != 7 {
		t.Errorf("Transport = %p with %d idle, want a clone of the default with 7", got, got.MaxIdleConns)
	}
	http.DefaultTransport = roundTripperFunc(nil)
	if got := Transport(); got.MaxIdleConns != fallback().MaxIdleConns {
		t.Errorf("without a default transport Transport has %d idle, want the fallback's %d", got.MaxIdleConns, fallback().MaxIdleConns)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestNextDial(t *testing.T) {
	conn := &net.TCPConn{}
	missing := errors.New("no such file")
	refused := errors.New("connection refused")
	denied := errors.New("permission denied")
	for _, tc := range []struct {
		name         string
		conn         net.Conn
		err, missed  error
		over, absent bool
		want         dialStep
	}{
		{"connected", conn, nil, nil, false, false, dialStep{conn: conn}},
		{"connected after waiting", conn, nil, missing, false, false, dialStep{conn: conn, missed: missing}},
		{"socket not there yet", nil, missing, nil, false, true, dialStep{err: missing, retry: true, missed: missing}},
		{"socket not listening yet", nil, refused, missing, false, true, dialStep{err: refused, retry: true, missed: refused}},
		{"another failure is final", nil, denied, nil, false, false, dialStep{err: denied}},
		{"another failure after waiting is final", nil, denied, missing, false, false, dialStep{err: denied, missed: missing}},
		{"the call ended on the first try", nil, missing, nil, true, true, dialStep{err: missing, retry: true, missed: missing}},
		{"the call ended after a miss answers the miss", nil, denied, missing, true, false, dialStep{err: missing, missed: missing}},
		{"the call ended on a miss after a miss answers the first miss", nil, refused, missing, true, true, dialStep{err: missing, missed: missing}},
	} {
		got := nextDial(tc.conn, tc.err, tc.missed, tc.over, tc.absent)
		if got != tc.want {
			t.Errorf("%s: nextDial = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestSocketErrorsAreClassified(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name         string
		err          error
		ctx          context.Context
		over, absent bool
	}{
		{"missing socket", &net.OpError{Err: os.NewSyscallError("connect", syscall.ENOENT)}, context.Background(), false, true},
		{"refused", &net.OpError{Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, context.Background(), false, true},
		{"denied", &net.OpError{Err: os.NewSyscallError("connect", syscall.EACCES)}, context.Background(), false, false},
		{"attempt timed out", timeoutError{}, context.Background(), true, false},
		{"call cancelled", errors.New("x"), gone, true, false},
	} {
		if got := ended(tc.ctx, tc.err); got != tc.over {
			t.Errorf("%s: ended = %v, want %v", tc.name, got, tc.over)
		}
		if got := notYetServed(tc.err); got != tc.absent {
			t.Errorf("%s: notYetServed = %v, want %v", tc.name, got, tc.absent)
		}
	}
}

func TestSocketWait(t *testing.T) {
	waits := []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond}
	for i, want := range []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond, 500 * time.Millisecond, 500 * time.Millisecond} {
		if got := socketWait(waits, i); got != want {
			t.Errorf("socketWait(%d) = %v, want %v", i, got, want)
		}
	}
}
