//purity:shell

package dbtunnel

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/url"
	"sync"
	"time"

	"github.com/whisk-run/contract/run"
)

func Local(remote, addr string) (string, error) {
	u, err := url.Parse(remote)
	if err != nil {
		return "", err
	}
	return localOf(u, addr), nil
}

func Remote(remote string) (addr, name string, err error) {
	u, err := url.Parse(remote)
	if err != nil {
		return "", "", err
	}
	return remoteOf(u)
}

func Startup(conn io.ReadWriter) ([]byte, error) {
	return readStartup(conn, startupTries)
}

func readStartup(conn io.ReadWriter, triesLeft int) ([]byte, error) {
	head, err := io.ReadAll(io.LimitReader(conn, 8))
	if err != nil {
		return nil, err
	}
	step := stepOf(head, triesLeft)
	if step.refuse {
		if _, err := conn.Write([]byte{'N'}); err != nil {
			return nil, err
		}
	}
	if step.err != nil {
		return nil, step.err
	}
	if step.again {
		return readStartup(conn, triesLeft-1)
	}
	rest, err := io.ReadAll(io.LimitReader(conn, int64(step.rest)))
	if err != nil {
		return nil, err
	}
	return startupMessage(head, rest, step.rest)
}

func Serve(ctx context.Context, o Options) (int, error) {
	var wg sync.WaitGroup
	defer wg.Wait()
	bounded, cancel := context.WithDeadline(ctx, o.Until)
	defer cancel()
	stop := context.AfterFunc(bounded, func() { _ = o.Listener.Close() })
	defer stop()
	return acceptFrom(bounded, o, &wg, 0)
}

func acceptFrom(ctx context.Context, o Options, wg *sync.WaitGroup, accepted int) (int, error) {
	conn, err := o.Listener.Accept()
	if err != nil {
		return accepted, acceptEnded(ctx.Err(), err)
	}
	if o.Opened != nil {
		o.Opened(conn.RemoteAddr().String())
	}
	wg.Add(1)
	run.Spawn(ctx, "db connect: a connection", func(ctx context.Context) error {
		defer wg.Done()
		stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
		defer stop()
		defer func() { _ = conn.Close() }()
		_ = carry(ctx, conn, o)
		return nil
	})
	return acceptFrom(ctx, o, wg, accepted+1)
}

func carry(ctx context.Context, local net.Conn, o Options) error {
	_ = local.SetDeadline(time.Now().Add(30 * time.Second))
	startup, err := Startup(local)
	if err != nil {
		return err
	}
	raw, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", o.Proxy)
	if err != nil {
		return err
	}
	defer func() { _ = raw.Close() }()
	remote, err := openProxy(ctx, raw, o, startup)
	if err != nil {
		return err
	}
	_ = local.SetDeadline(time.Time{})
	_ = raw.SetDeadline(time.Time{})
	relay(ctx, local, remote)
	return nil
}

func openProxy(ctx context.Context, raw net.Conn, o Options, startup []byte) (*tls.Conn, error) {
	_ = raw.SetDeadline(time.Now().Add(30 * time.Second))
	if err := askTLS(raw); err != nil {
		return nil, err
	}
	remote := tls.Client(raw, clientConfig(o.TLS, o.Name))
	if err := remote.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	if _, err := remote.Write(startup); err != nil {
		return nil, err
	}
	return remote, nil
}

func askTLS(raw io.ReadWriter) error {
	if _, err := raw.Write(sslRequestMessage()); err != nil {
		return err
	}
	answer, err := io.ReadAll(io.LimitReader(raw, 1))
	if err != nil {
		return err
	}
	return proxyAccepted(answer)
}

func relay(ctx context.Context, local, remote io.ReadWriter) {
	done := make(chan struct{}, 2)
	run.Spawn(ctx, "db connect: to the proxy", func(context.Context) error { _, _ = io.Copy(remote, local); done <- struct{}{}; return nil })
	run.Spawn(ctx, "db connect: from the proxy", func(context.Context) error { _, _ = io.Copy(local, remote); done <- struct{}{}; return nil })
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func clientConfig(base *tls.Config, name string) *tls.Config {
	cfg := ownConfig(base)
	cfg.ServerName = name
	return cfg
}

func ownConfig(base *tls.Config) *tls.Config {
	if base == nil {
		return &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return base.Clone()
}
