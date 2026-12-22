//purity:shell

package activation

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
)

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

func Track(lis net.Listener) *Listener { return &Listener{Listener: lis} }

func (l *Listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		stopped := l.stopped.Load()
		if stopped {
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

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.done)
	return err
}
