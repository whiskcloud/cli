//purity:shell

package runhttp

import (
	"context"
	"net"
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
