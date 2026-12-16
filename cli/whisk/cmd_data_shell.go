//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
)

func dbCmd(s *session) *cobra.Command {
	db := &cobra.Command{Use: "db", Short: "The app's database: SQL, the schema, a read-only tunnel, a restore point"}
	url := dbUrlCommand(func(cmd *cobra.Command, _ []string) error {
		environment, _ := cmd.Flags().GetString("env")
		private, _ := cmd.Flags().GetBool("private")
		return s.dbURL(environment, private)
	})
	url.Flags().String("env", "", "the environment; production when omitted")
	url.Flags().Bool("private", false, "print the address inside the platform even though it does not answer from outside")
	snapshot := dbSnapshotCommand(func(cmd *cobra.Command, _ []string) error {
		environment, _ := cmd.Flags().GetString("env")
		return s.dbSnapshot(environment)
	})
	snapshot.Flags().String("env", "", "the environment; production when omitted")
	db.AddCommand(queryCmd(s), dbSchemaCmd(s), shellCmd(s), dbConnectCmd(s), url, snapshot, dbImportCmd(s))
	return db
}

func (s *session) dbURL(environment string, private bool) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	u, err := client.DatabaseURL(s.ctx, org, app, environment)
	if err != nil {
		return wrap(err)
	}
	if refused := dbUrlGate(private, u); refused != nil {
		return refused
	}
	s.printer.Result(dbUrlResult(org, app, u), func(w io.Writer) {
		fmt.Fprintln(w, u.URL)
		fmt.Fprintln(s.env.Stderr, dbUrlValidLine(u, time.Local))
	})
	return nil
}

func (s *session) dbSnapshot(environment string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	snap, err := client.SnapshotDatabase(s.ctx, org, app, environment)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "snapshot": snap}, func(w io.Writer) {
		for _, line := range snapshotLines(snap) {
			fmt.Fprintln(w, line)
		}
	})
	return nil
}
