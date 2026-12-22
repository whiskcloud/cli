//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/dev"
	"github.com/whisk-run/contract/run/runhttp"
)

func tunnelCmd(s *session) *cobra.Command {
	c := tunnelCommand(func(cmd *cobra.Command, args []string) error {
		port, _ := cmd.Flags().GetInt("port")
		minutes, _ := cmd.Flags().GetInt("minutes")
		return s.tunnel(args[0], port, minutes)
	})
	f := c.Flags()
	f.Int("port", 3000, "the whisk dev edge port; deliveries go to port+1, its webhook ingress")
	f.Int("minutes", 60, "how long to forward for")
	return c
}

func (s *session) tunnel(name string, port, minutes int) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	sources, err := client.ListWebhooks(s.ctx, org, app)
	if err != nil {
		return wrap(err)
	}
	src, ok := findSource(sources, name)
	if !ok {
		return unknownSource(app, name, sources)
	}
	target := fmt.Sprintf("http://127.0.0.1:%d", port+1)
	log := s.env.Stderr
	fmt.Fprintf(log, "tunnel: paste this into the provider: %s\n", src.URL)
	fmt.Fprintf(log, "tunnel: forwarding verified deliveries to %s%s for %dm\n", target, src.Handler, minutes)

	forwarder := runhttp.Client(30 * time.Second)
	ctx, stop := signal.NotifyContext(s.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	n, err := dev.Tunnel(ctx, dev.TunnelOptions{
		Source: src.Name, Handler: src.Handler, Target: target,
		Lifetime: time.Duration(minutes) * time.Minute,
		Deliveries: func(ctx context.Context) ([]dev.Delivery, error) {
			events, err := client.WebhookEvents(ctx, org, app, src.Name, dev.TunnelBacklog)
			if err != nil {
				return nil, err
			}
			return deliveries(events), nil
		},
		Post: func(ctx context.Context, d dev.Delivery) (int, error) {
			return dev.PostDelivery(ctx, forwarder, target, src.Handler, d)
		},
		Log: log,
	})
	if err != nil {
		return err
	}
	s.printer.Result(
		map[string]any{"source": src.Name, "url": src.URL, "handler": src.Handler, "forwarded": n},
		func(w io.Writer) {
			fmt.Fprintf(w, "tunnel: closed after forwarding %d deliveries to %s\n", n, src.Handler)
		})
	return nil
}
