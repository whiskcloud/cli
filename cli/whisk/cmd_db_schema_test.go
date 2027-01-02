package whisk

import (
	"io/fs"
	"slices"
	"syscall"
	"testing"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestSchemaText(t *testing.T) {
	two := int64(2)
	def := "''::text"
	bold := func(s string) string { return "<b>" + s + "</b>" }
	dim := func(s string) string { return "<d>" + s + "</d>" }
	notes := apitypes.DatabaseTable{Schema: "public", Name: "notes", Kind: "table", RowEstimate: &two,
		Columns:     []apitypes.DatabaseColumn{{Name: "id", Type: "integer"}, {Name: "body", Type: "text", Nullable: true, Default: &def}},
		Constraints: []apitypes.DatabaseConstraint{{Name: "notes_pkey", Kind: "primary_key", Definition: "PRIMARY KEY (id)"}}}
	for _, c := range []struct {
		name string
		in   api.DBSchema
		want string
	}{
		{"no tables", api.DBSchema{Database: "main", Postgres: "17.11"}, "<d>PostgreSQL 17.11</d>\nmain has no tables yet.\n"},
		{"no tables, no version", api.DBSchema{Database: "main"}, "main has no tables yet.\n"},
		{"one table", api.DBSchema{Postgres: "17.11", Tables: []apitypes.DatabaseTable{notes}},
			"<d>PostgreSQL 17.11</d>\n<b>public.notes</b> (about 2 rows)\n  id integer not null\n  body text default ''::text\n  <d>PRIMARY KEY (id)</d>\n"},
		{"uncounted view, truncated", api.DBSchema{Truncated: true, Tables: []apitypes.DatabaseTable{{Schema: "public", Name: "v", Kind: "materialized_view"}, {Schema: "public", Name: "t", Kind: "table"}}},
			"<b>public.v</b> (materialized view)\n<b>public.t</b> (rows not counted yet)\n(first 2 tables shown)\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := schemaText(c.in, bold, dim); got != c.want {
				t.Errorf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestTablesNamed(t *testing.T) {
	table := func(schema, name string) apitypes.DatabaseTable {
		return apitypes.DatabaseTable{Schema: schema, Name: name}
	}
	all := api.DBSchema{Database: "main", Truncated: true, Tables: []apitypes.DatabaseTable{table("public", "notes"), table("public", "jobs"), table("old", "notes")}}
	for _, c := range []struct {
		name    string
		ask     []string
		want    []string
		refused string
	}{
		{"none named", nil, []string{"public.notes", "public.jobs", "old.notes"}, ""},
		{"a name in two schemas", []string{"notes"}, []string{"public.notes", "old.notes"}, ""},
		{"with its schema", []string{"old.notes", "jobs"}, []string{"public.jobs", "old.notes"}, ""},
		{"one that is missing", []string{"jobs", "nope"}, nil, "main has no table nope among its first 3."},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, refused := tablesNamed(all, c.ask)
			if refused != nil || c.refused != "" {
				if refused == nil || refused.Message != c.refused {
					t.Fatalf("got %v want %q", refused, c.refused)
				}
				return
			}
			names := lo.Map(got.Tables, func(d apitypes.DatabaseTable, _ int) string { return d.Schema + "." + d.Name })
			if !slices.Equal(names, c.want) {
				t.Errorf("got %v want %v", names, c.want)
			}
		})
	}
}

func TestBodyReadError(t *testing.T) {
	err := bodyReadError("@missing.json", &fs.PathError{Op: "open", Path: "/work/missing.json", Err: syscall.ENOENT})
	if err.Code != "INVALID_REQUEST" || err.Message != "The body could not be read: open /work/missing.json: no such file or directory" ||
		err.Fix != "Check the path after @, relative to the working directory." || err.Details["data"] != "@missing.json" {
		t.Errorf("%+v", err)
	}
}
