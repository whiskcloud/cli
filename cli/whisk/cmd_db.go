package whisk

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func printQuery(s *session, org, app string, res api.QueryResult) {
	v := map[string]any{"org": org, "app": app, "environment": res.Environment, "database": res.Database, "columns": res.Columns, "rows": res.Rows,
		"row_count": res.RowCount, "truncated": res.Truncated, "command": res.Command, "effect": res.Effect, "duration_ms": res.DurationMS}
	if res.RestorePoint != nil {
		v["restore_point"] = res.RestorePoint
	}
	s.printer.Result(v, func(w io.Writer) { printRows(s, w, res) })
}

func printRows(s *session, w io.Writer, res api.QueryResult) {
	if len(res.Columns) == 0 {
		fmt.Fprintln(w, res.Command)
	} else {
		rows := make([][]string, 0, len(res.Rows))
		for _, r := range res.Rows {
			cells := make([]string, len(r))
			for i, v := range r {
				if v == nil {
					cells[i] = "null"
				} else {
					cells[i] = strings.ReplaceAll(*v, "\n", `\n`)
				}
			}
			rows = append(rows, cells)
		}
		s.printer.Table(w, res.Columns, rows)
		if res.Truncated {
			fmt.Fprintf(w, "(%d rows, first %d shown; raise --limit for more)\n", res.RowCount, len(res.Rows))
		} else {
			fmt.Fprintf(w, "(%d rows)\n", res.RowCount)
		}
	}
	if res.RestorePoint != nil {
		fmt.Fprintf(w, "Restore point %s taken first. %s\n", res.RestorePoint.ID, undoLine(*res.RestorePoint))
	}
}

func dbSchemaCmd(s *session) *cobra.Command {
	var environment, database string
	c := &cobra.Command{
		Use:   "schema [--env name] [--database name]",
		Short: "Print the database's tables, columns, keys and estimated row counts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			sc, err := client.DatabaseSchema(s.ctx, org, app, environment, database)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "environment": sc.Environment, "database": sc.Database, "postgres": sc.Postgres, "tables": sc.Tables, "truncated": sc.Truncated}, func(w io.Writer) {
				if sc.Postgres != "" {
					fmt.Fprintln(w, s.printer.Dim("PostgreSQL "+sc.Postgres))
				}
				if len(sc.Tables) == 0 {
					fmt.Fprintf(w, "%s has no tables yet.\n", sc.Database)
					return
				}
				for _, t := range sc.Tables {
					rows := "rows not counted yet"
					if t.RowEstimate != nil {
						rows = fmt.Sprintf("about %d rows", *t.RowEstimate)
					}
					if t.Kind != "table" {
						rows = strings.ReplaceAll(t.Kind, "_", " ")
					}
					fmt.Fprintf(w, "%s (%s)\n", s.printer.Bold(t.Schema+"."+t.Name), rows)
					for _, col := range t.Columns {
						line := "  " + col.Name + " " + col.Type
						if !col.Nullable {
							line += " not null"
						}
						if col.Default != nil {
							line += " default " + *col.Default
						}
						fmt.Fprintln(w, line)
					}
					for _, k := range t.Constraints {
						fmt.Fprintln(w, "  "+s.printer.Dim(k.Definition))
					}
				}
				if sc.Truncated {
					fmt.Fprintf(w, "(first %d tables shown)\n", len(sc.Tables))
				}
			})
			return nil
		},
	}
	c.Flags().StringVar(&environment, "env", "", "the environment; production when omitted")
	c.Flags().StringVar(&database, "database", "", "one of the environment's restored copies instead of its database")
	return c
}

func queryCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   `query ["<sql>" | --file script.sql | --confirm <code>] [--env name] [--database name] [--limit 1000]`,
		Short: "Run SQL on the app's database and print the rows",
		Long: `Runs SQL on the environment's database on the platform, in one transaction, and prints the
last statement's rows and what the SQL did. Values come back as PostgreSQL prints them.

Reads and additions (select, insert, create) run at once. SQL that would change or remove
existing data (update, delete, upserts, drop, alter, truncate, create or replace) is tried,
rolled back and answered with CONFIRM_REQUIRED: the effect, and a code. Run
whisk db query --confirm <code> within ten minutes to do it; a restore point is taken first
and the SQL commits only if it does the same again.

Statements run for at most 30 seconds, at most --limit rows are printed (10000 at most), and
every call is audited.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}

func shellCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "shell [--env name] [--database name]",
		Short: "Type SQL at a prompt; each statement runs through whisk db query",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

type querySource struct {
	FromFile  bool
	FromStdin bool
	Arg       string
	Refused   *output.Error
}

func querySourceOf(args []string, file string) querySource {
	switch {
	case file != "" && len(args) > 0:
		return querySource{Refused: output.New("INVALID_REQUEST", "Give the SQL as the argument or with --file, not both.", "Drop one of them.", nil)}
	case file != "":
		return querySource{FromFile: true}
	case len(args) == 1 && args[0] == "-":
		return querySource{FromStdin: true}
	case len(args) == 1:
		return querySource{Arg: args[0]}
	}
	return querySource{}
}

func queryFilePath(workDir, file string) string {
	return lo.Ternary(filepath.IsAbs(file), file, filepath.Join(workDir, file))
}

func queryFileError(file string, err error) *output.Error {
	return output.New("INVALID_REQUEST", "The file could not be read: "+err.Error(), "Check the path.", map[string]any{"file": file})
}

func queryRefusal(confirm, sql string) *output.Error {
	switch {
	case confirm != "" && sql != "":
		return output.New("INVALID_REQUEST", "--confirm runs the SQL its preview held back, so it takes no SQL of its own.", "Run whisk db query --confirm <code> alone.", nil)
	case confirm == "" && sql == "":
		return output.New("INVALID_REQUEST", "There is no SQL to run.", `Pass the SQL as the argument, a file with --file, or - to read it from stdin.`, nil)
	}
	return nil
}

func shellStep(buf, line string) (string, string) {
	pending := buf + line + "\n"
	if strings.HasSuffix(strings.TrimSpace(line), ";") {
		return "", pending
	}
	return pending, ""
}

func shellPrompt(name, buf string) string {
	return name + lo.Ternary(buf == "", "=> ", "-> ")
}

func shellEnvName(environment string) string {
	return lo.Ternary(environment == "", "production", environment)
}

func confirmAnswer(answered bool, text string) bool {
	return answered && strings.TrimSpace(strings.ToLower(text)) == "yes"
}

func confirmCodeOf(err error) (string, string, bool) {
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Code != "CONFIRM_REQUIRED" {
		return "", "", false
	}
	code, _ := ae.Details["code"].(string)
	return code, ae.Message, true
}
