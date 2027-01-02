//purity:shell

package whisk

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/over"
)

func dbTarget(cmd *cobra.Command) (string, string) {
	environment, _ := cmd.Flags().GetString("env")
	database, _ := cmd.Flags().GetString("database")
	return environment, database
}

func queryCmd(s *session) *cobra.Command {
	c := queryCommand(func(cmd *cobra.Command, args []string) error {
		environment, database := dbTarget(cmd)
		file, _ := cmd.Flags().GetString("file")
		confirm, _ := cmd.Flags().GetString("confirm")
		limit, _ := cmd.Flags().GetInt("limit")
		return s.runQuery(api.QueryRequest{Environment: environment, Database: database, Confirm: confirm, Limit: limit}, args, file)
	})
	c.Flags().String("env", "", "the environment; production when omitted")
	c.Flags().String("database", "", "one of the environment's restored copies instead of its database")
	c.Flags().String("file", "", "read the SQL from this file")
	c.Flags().String("confirm", "", "run the SQL a preview held back, by its code")
	c.Flags().Int("limit", 1000, "the most rows to print")
	return c
}

func (s *session) querySQL(args []string, file string) (string, error) {
	src := querySourceOf(args, file)
	if src.Refused != nil {
		return "", src.Refused
	}
	if src.FromFile {
		raw, err := os.ReadFile(queryFilePath(s.env.Dir, file))
		if err != nil {
			return "", queryFileError(file, err)
		}
		return string(decodeText(raw)), nil
	}
	if src.FromStdin {
		raw, err := io.ReadAll(s.env.Stdin)
		return string(decodeText(raw)), err
	}
	return src.Arg, nil
}

func (s *session) runQuery(req api.QueryRequest, args []string, file string) error {
	sql, err := s.querySQL(args, file)
	if err != nil {
		return err
	}
	if refused := queryRefusal(req.Confirm, sql); refused != nil {
		return refused
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	res, err := client.QueryDatabase(s.ctx, org, app, api.QueryRequest{Environment: req.Environment, Database: req.Database, Confirm: req.Confirm, Limit: req.Limit, SQL: sql})
	if err != nil {
		return wrap(err)
	}
	printQuery(s, org, app, res)
	return nil
}

func shellCmd(s *session) *cobra.Command {
	c := shellCommand(func(cmd *cobra.Command, _ []string) error {
		environment, database := dbTarget(cmd)
		return s.runShell(environment, database)
	})
	c.Flags().String("env", "", "the environment; production when omitted")
	c.Flags().String("database", "", "one of the environment's restored copies instead of its database")
	return c
}

func (s *session) runShell(environment, database string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	name := shellEnvName(environment)
	fmt.Fprintf(s.env.Stderr, "SQL on %s/%s (%s). End each statement with ; and press Ctrl-D to leave.\n", org, app, name)
	in := bufio.NewScanner(s.env.Stdin)
	in.Buffer(make([]byte, 64<<10), 1<<20)
	fmt.Fprint(s.env.Stderr, shellPrompt(name, ""))
	over.While(typing{}, func(t typing) bool { return !t.ended }, func(t typing) typing {
		line, more := nextLine(in)
		if !more {
			return typing{ended: true}
		}
		next, sql := shellStep(t.buf, line)
		s.shellRun(client, org, app, sql, api.QueryRequest{SQL: sql, Environment: environment, Database: database}, in)
		fmt.Fprint(s.env.Stderr, shellPrompt(name, next))
		return typing{buf: next}
	})
	fmt.Fprintln(s.env.Stderr)
	return nil
}

func (s *session) shellRun(client *api.Client, org, app, sql string, req api.QueryRequest, in *bufio.Scanner) {
	pending := sql == ""
	if pending {
		return
	}
	first, firstErr := client.QueryDatabase(s.ctx, org, app, req)
	res, err := s.confirmed(client, org, app, in, first, firstErr)
	if err != nil {
		s.shellFailed(err)
		return
	}
	s.printBlocks(s.env.Stdout, queryBlocks(res))
}

func (s *session) confirmed(client *api.Client, org, app string, in *bufio.Scanner, res api.QueryResult, err error) (api.QueryResult, error) {
	code, message, confirm := confirmCodeOf(err)
	if confirm {
		return s.shellConfirm(client, org, app, code, message, in)
	}
	return res, err
}

func nextLine(in *bufio.Scanner) (string, bool) {
	more := in.Scan()
	return in.Text(), more
}

func (s *session) shellConfirm(client *api.Client, org, app, code, message string, in *bufio.Scanner) (api.QueryResult, error) {
	fmt.Fprintln(s.env.Stderr, message)
	fmt.Fprint(s.env.Stderr, "Type yes to do it (a restore point is taken first): ")
	text, answered := nextLine(in)
	yes := confirmAnswer(answered, text)
	if !yes {
		fmt.Fprintln(s.env.Stderr, "Not run; nothing was changed.")
		return api.QueryResult{}, errNotRun
	}
	return client.QueryDatabase(s.ctx, org, app, api.QueryRequest{Confirm: code})
}

func (s *session) shellFailed(err error) {
	if errors.Is(err, errNotRun) {
		return
	}
	e, typed := errors.AsType[*output.Error](wrap(err))
	if typed {
		s.printer.Block(s.env.Stderr, e)
		return
	}
	fmt.Fprintln(s.env.Stderr, err)
}

var errNotRun = errors.New("not run")

func dbSchemaCmd(s *session) *cobra.Command {
	c := schemaCommand(func(cmd *cobra.Command, args []string) error {
		environment, database := dbTarget(cmd)
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		all, err := client.DatabaseSchema(s.ctx, org, app, environment, database)
		if err != nil {
			return wrap(err)
		}
		sc, missing := tablesNamed(all, args)
		if missing != nil {
			return missing
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "environment": sc.Environment, "database": sc.Database, "postgres": sc.Postgres, "tables": sc.Tables, "truncated": sc.Truncated}, func(w io.Writer) {
			fmt.Fprint(w, schemaText(sc, s.printer.Bold, s.printer.Dim))
		})
		return nil
	})
	c.Flags().String("env", "", "the environment; production when omitted")
	c.Flags().String("database", "", "one of the environment's restored copies instead of its database")
	return c
}

func printQuery(s *session, org, app string, res api.QueryResult) {
	s.printer.Result(queryResultFields(org, app, res), func(w io.Writer) { s.printBlocks(w, queryBlocks(res)) })
}
