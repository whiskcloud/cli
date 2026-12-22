//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/dev"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/stub"
)

func devCmd(s *session) *cobra.Command {
	c := devCommand(func(cmd *cobra.Command, args []string) error { return s.runDev(cmd.Flags(), args) })
	f := c.Flags()
	f.String("as", "", "sign in as this email; absent means every request is anonymous")
	f.String("name", "", "display name for --as")
	f.String("audience", "team", "team or customer")
	f.String("groups", "", "comma-separated groups for --as")
	f.String("roles", "owner", "comma-separated org roles for --as")
	f.String("flags", "", "comma-separated feature flags whisk.yaml declares, on for every request here")
	f.Int("port", 3000, "edge port; the api is port+1 and the internal listener port+2")
	f.Bool("down", false, "stop the local stack")
	f.Bool("wipe", false, "with --down: also delete the database and storage volumes")
	f.Bool("status", false, "start the stack, print its addresses and exit")
	c.AddCommand(tunnelCmd(s))
	return c
}

func (s *session) devOptions(flags *pflag.FlagSet, m manifest.Manifest) dev.Options {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	port, _ := flags.GetInt("port")
	return dev.Options{AppDir: s.env.Dir, Manifest: m, Port: port, Log: s.env.Stderr, Flags: stub.SplitList(text("flags")),
		Identity: devIdentity{As: text("as"), Name: text("name"), Audience: text("audience"), Groups: stub.SplitList(text("groups")), Roles: stub.SplitList(text("roles"))}}
}

func (s *session) runDev(flags *pflag.FlagSet, args []string) error {
	m, err := loadManifest(s.env.Dir)
	if err != nil {
		return err
	}
	down, _ := flags.GetBool("down")
	wipe, _ := flags.GetBool("wipe")
	status, _ := flags.GetBool("status")
	log := s.env.Stderr
	if down {
		return dev.Down(s.ctx, s.env.Dir, m, wipe, log)
	}
	if err := dev.CheckDocker(s.ctx); err != nil {
		return dockerMissing(err)
	}
	o := s.devOptions(flags, m)
	wanted := devRun{down: down, status: status}
	commerce, err := s.engineSetting(wanted.engine(m.Commerce, "medusa"), "WHISK_COMMERCE_ENGINE=", s.devEngine)
	if err != nil {
		return err
	}
	content, err := s.engineSetting(wanted.engine(m.Content, "payload"), "WHISK_CONTENT_ENGINE=", s.devContentEngine)
	if err != nil {
		return err
	}
	o.Env = slices.Concat(o.Env, commerce, content)
	st, err := dev.Up(s.ctx, o, log)
	if err != nil {
		return devStackFault(err)
	}
	if status {
		s.printer.Result(st.Status(), func(w io.Writer) { fmt.Fprintln(w, dev.JSON(st.Status())) })
		return nil
	}
	return s.serveDev(o, st, args)
}

func (s *session) engineSetting(wanted bool, key string, engine func() (string, error)) ([]string, error) {
	if !wanted {
		return nil, nil
	}
	at, err := engine()
	if err != nil {
		return nil, err
	}
	return []string{key + at}, nil
}

func (s *session) serveDev(o dev.Options, st dev.Stack, args []string) error {
	log := s.env.Stderr
	fmt.Fprintf(log, "dev: postgres %s\n", st.Plan.DirectURL)
	fmt.Fprintf(log, "dev: DATABASE_URL %s (through pgbouncer, transaction mode)\n", st.Plan.DatabaseURL)
	fmt.Fprintf(log, "dev: inngest ui %s\n", st.Plan.InngestURL)
	_, _ = io.WriteString(log, devNoCommandNote(args, o.Identity.As))
	ctx, stop := signal.NotifyContext(s.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := dev.RunStub(ctx, o, st, args); err != nil {
		return devStubFault(err, o.Port)
	}
	fmt.Fprintln(log, "dev: stopped; containers keep running for a fast restart (whisk dev --down stops them)")
	return nil
}
