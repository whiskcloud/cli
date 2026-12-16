package activation

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const firstFD = 3

type Env struct {
	PID, FDs, Names string
	Self            int
}

func Pick(e Env, name string) (int, bool, error) {
	if e.FDs == "" {
		return 0, false, nil
	}
	if pid, err := strconv.Atoi(e.PID); err != nil || pid != e.Self {
		return 0, false, nil
	}
	n, err := strconv.Atoi(e.FDs)
	if err != nil || n < 0 {
		return 0, false, fmt.Errorf("LISTEN_FDS %q is not a count", e.FDs)
	}
	if n == 0 {
		return 0, false, nil
	}
	if e.Names == "" {
		if n == 1 {
			return firstFD, true, nil
		}
		return 0, false, fmt.Errorf("systemd passed %d sockets without names, so none is known to be %q", n, name)
	}
	names := strings.Split(e.Names, ":")
	if len(names) != n {
		return 0, false, fmt.Errorf("LISTEN_FDS is %d but LISTEN_FDNAMES names %d", n, len(names))
	}
	for i, got := range names {
		if got == name {
			return firstFD + i, true, nil
		}
	}
	return 0, false, fmt.Errorf("systemd passed the sockets %q and none is named %q", e.Names, name)
}

func Listen(name, addr string) (*Listener, error) {
	fd, ok, err := Pick(Env{PID: os.Getenv("LISTEN_PID"), FDs: os.Getenv("LISTEN_FDS"), Names: os.Getenv("LISTEN_FDNAMES"), Self: os.Getpid()}, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		lis, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, err
		}
		return Track(lis), nil
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	lis, err := net.FileListener(f)
	if err != nil {
		return nil, fmt.Errorf("socket %q from systemd: %w", name, err)
	}
	return Track(lis), nil
}

type Listener struct {
	net.Listener
	open    sync.WaitGroup
	stopped atomic.Bool
}

func Track(lis net.Listener) *Listener { return &Listener{Listener: lis} }

func (l *Listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		if l.stopped.Load() {
			return nil, http.ErrServerClosed
		}
		return nil, err
	}
	l.open.Add(1)
	return &trackedConn{Conn: c, done: l.open.Done}, nil
}

func (l *Listener) Drain(ctx context.Context) error {
	done := make(chan struct{})
	go func() { l.open.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("connections still open when the stop's time ran out: %w", ctx.Err())
	}
}

type trackedConn struct {
	net.Conn
	once sync.Once
	done func()
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.done)
	return err
}
