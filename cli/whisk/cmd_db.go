package whisk

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func queryResultFields(org, app string, res api.QueryResult) map[string]any {
	v := map[string]any{"org": org, "app": app, "environment": res.Environment, "database": res.Database, "columns": res.Columns, "rows": res.Rows,
		"row_count": res.RowCount, "truncated": res.Truncated, "command": res.Command, "effect": res.Effect, "duration_ms": res.DurationMS}
	if res.RestorePoint != nil {
		return lo.Assign(v, map[string]any{"restore_point": res.RestorePoint})
	}
	return v
}

func queryBlocks(res api.QueryResult) []reportBlock {
	return slices.Concat(rowBlocks(res), restorePointBlocks(res.RestorePoint))
}

func rowBlocks(res api.QueryResult) []reportBlock {
	if len(res.Columns) == 0 {
		return []reportBlock{{Text: res.Command}}
	}
	rows := lo.Map(res.Rows, func(r []*string, _ int) []string {
		return lo.Map(r, func(v *string, _ int) string { return cellText(v) })
	})
	return []reportBlock{{Header: res.Columns, Rows: rows}, {Text: rowCountText(res)}}
}

func rowCountText(res api.QueryResult) string {
	if res.Truncated {
		return fmt.Sprintf("(%d rows, first %d shown; raise --limit for more)", res.RowCount, len(res.Rows))
	}
	return fmt.Sprintf("(%d rows)", res.RowCount)
}

func cellText(v *string) string {
	if v == nil {
		return "null"
	}
	return strings.ReplaceAll(*v, "\n", `\n`)
}

func restorePointBlocks(snap *api.Snapshot) []reportBlock {
	if snap == nil {
		return nil
	}
	return []reportBlock{{Text: fmt.Sprintf("Restore point %s taken first. %s", snap.ID, undoLine(*snap))}}
}

func schemaText(sc api.DBSchema, bold, dim func(string) string) string {
	if len(sc.Tables) == 0 {
		return lo.Ternary(sc.Postgres != "", dim("PostgreSQL "+sc.Postgres)+"\n", "") + sc.Database + " has no tables yet.\n"
	}
	head := lo.Ternary(sc.Postgres != "", []string{dim("PostgreSQL " + sc.Postgres)}, nil)
	tables := lo.FlatMap(sc.Tables, func(t apitypes.DatabaseTable, _ int) []string {
		return slices.Concat([]string{bold(t.Schema+"."+t.Name) + " (" + tableRows(t) + ")"},
			lo.Map(t.Columns, func(col apitypes.DatabaseColumn, _ int) string { return columnLine(col) }),
			lo.Map(t.Constraints, func(k apitypes.DatabaseConstraint, _ int) string { return "  " + dim(k.Definition) }))
	})
	tail := lo.Ternary(sc.Truncated, []string{fmt.Sprintf("(first %d tables shown)", len(sc.Tables))}, nil)
	return strings.Join(slices.Concat(head, tables, tail), "\n") + "\n"
}

func tablesNamed(sc api.DBSchema, names []string) (api.DBSchema, *output.Error) {
	if len(names) == 0 {
		return sc, nil
	}
	missing := lo.Reject(names, func(n string, _ int) bool {
		return lo.ContainsBy(sc.Tables, func(t apitypes.DatabaseTable) bool { return tableIs(t, n) })
	})
	if len(missing) > 0 {
		return sc, output.New("NOT_FOUND", sc.Database+" has no table "+strings.Join(missing, ", ")+lo.Ternary(sc.Truncated, fmt.Sprintf(" among its first %d", len(sc.Tables)), "")+".",
			"Run whisk db schema with no table to list them all.", map[string]any{"tables": missing})
	}
	return api.DBSchema{Environment: sc.Environment, Database: sc.Database, Postgres: sc.Postgres,
		Tables: lo.Filter(sc.Tables, func(t apitypes.DatabaseTable, _ int) bool {
			return lo.ContainsBy(names, func(n string) bool { return tableIs(t, n) })
		})}, nil
}

func tableIs(t apitypes.DatabaseTable, name string) bool {
	return name == t.Name || name == t.Schema+"."+t.Name
}

func tableRows(t apitypes.DatabaseTable) string {
	switch {
	case t.Kind != "table":
		return strings.ReplaceAll(t.Kind, "_", " ")
	case t.RowEstimate != nil:
		return fmt.Sprintf("about %d rows", *t.RowEstimate)
	}
	return "rows not counted yet"
}

func columnLine(col apitypes.DatabaseColumn) string {
	return "  " + col.Name + " " + col.Type + lo.Ternary(col.Nullable, "", " not null") + lo.Ternary(col.Default != nil, " default "+lo.FromPtr(col.Default), "")
}

func schemaCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "schema [table...] [--env name] [--database name]",
		Short: "Print the database's tables, or the ones named, with columns, keys and estimated row counts",
		Args:  cobra.ArbitraryArgs,
		RunE:  run,
	}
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

type typing struct {
	buf   string
	ended bool
}
