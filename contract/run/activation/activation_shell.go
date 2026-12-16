//purity:shell

package activation

import (
	"context"
	"net"
	"net/http"
	"time"
)

func (l *Listener) Stop(ctx context.Context, srv *http.Server) error {
	l.stopped.Store(true)
	_ = l.Listener.Close()
	srv.SetKeepAlivesEnabled(false)
	drained := l.Drain(ctx)
	shutdown := srv.Shutdown(ctx)
	return settled(drained, shutdown, net.ErrClosed)
}

func (l *Listener) Serve(ctx context.Context, srv *http.Server, grace time.Duration) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.WithoutCancel(ctx), grace)
	defer cancel()
	stopped := l.Stop(shut, srv)
	return settled(stopped, <-served, http.ErrServerClosed)
}
