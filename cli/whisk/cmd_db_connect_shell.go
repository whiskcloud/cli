//purity:shell

package whisk

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/dbtunnel"
)

func dbConnectCmd(s *session) *cobra.Command {
	c := dbConnectCommand(func(cmd *cobra.Command, args []string) error {
		environment, _ := cmd.Flags().GetString("env")
		port, _ := cmd.Flags().GetInt("port")
		return s.dbConnect(environment, port)
	})
	c.Flags().String("env", "", "the environment; production when omitted")
	c.Flags().Int("port", 5433, "the port on 127.0.0.1 to listen on; 0 takes any")
	return c
}

func (s *session) dbConnect(environment string, port int) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	u, err := client.DatabaseReader(s.ctx, org, app, environment)
	if err != nil {
		return wrap(err)
	}
	private := api.PrivateURL(u)
	if private {
		return tunnelPrivate(u)
	}
	proxy, name, err := dbtunnel.Remote(u.URL)
	if err != nil {
		return err
	}
	lis, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return portTaken(port)
	}
	local, err := dbtunnel.Local(u.URL, lis.Addr().String())
	if err != nil {
		_ = lis.Close()
		return err
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "environment": u.Environment, "url": local, "read_only": true, "expires_at": u.ExpiresAt.UTC().Format(time.RFC3339)}, func(w io.Writer) {
		fmt.Fprintln(w, local)
	})
	log := s.env.Stderr
	fmt.Fprintf(log, "db connect: read-only on %s until %s; Ctrl-C closes it. Every connection is audited.\n", u.Environment, at(localZone(), u.ExpiresAt))
	ctx, stop := signal.NotifyContext(s.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	n, err := dbtunnel.Serve(ctx, dbtunnel.Options{Listener: lis, Proxy: proxy, Name: name, Until: u.ExpiresAt,
		Opened: func(string) { fmt.Fprintln(log, "db connect: a connection opened") }})
	fmt.Fprintf(log, "db connect: closed after %d connections\n", n)
	return err
}
