//purity:shell

package whisk

import (
	stderrors "errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/manifest"
)

func versionCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the CLI, API and conventions versions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s.printer.Result(map[string]any{"conventions": contract.Version}, func(w io.Writer) {
				fmt.Fprintf(w, "%s %s (api %s, conventions %d)\n", s.program(), Version, output.APIVersion, contract.Version)
			})
			return nil
		},
	}
}

func skillCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "skill [file]",
		Short: "Print the skill document an agent reads first, or one of its files",
		Long: "Print SKILL.md, what every app needs. With a file name SKILL.md names, such as\n" +
			"identity.md, print that file: the rest of a section an app needs only sometimes.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			named := len(args) == 1
			if named {
				return s.printSkillFile(args[0])
			}
			s.printer.Result(map[string]any{"skill": contract.Skill, "conventions": contract.Version}, func(w io.Writer) {
				fmt.Fprint(w, contract.Skill)
			})
			return nil
		},
	}
}

func (s *session) printSkillFile(arg string) error {
	name := skillFileName(arg)
	text, ok := contract.SkillFileNamed(name)
	if !ok {
		return unknownSkillFile(arg, contract.SkillFiles())
	}
	s.printer.Result(map[string]any{"file": name, "text": text, "conventions": contract.Version}, func(w io.Writer) {
		fmt.Fprint(w, text)
	})
	return nil
}

func errorsCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "errors <CODE>",
		Short: "Explain an error code and its fix",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			code := strings.ToUpper(args[0])
			entry, ok := errors.Lookup(code)
			if !ok {
				return output.New("NOT_FOUND", code+" is not a known error code.", "Run whisk errors with one of the codes from errors.md; codes are upper snake case.", map[string]any{"known": errors.Codes()})
			}
			section, _ := errors.Section(code)
			s.printer.Result(map[string]any{
				"code": entry.Code, "status": entry.Status, "surfaces": entry.Surfaces,
				"when": entry.When, "fix": entry.Fix, "docs": errors.DocsBase + code, "example": entry.Example,
			}, func(w io.Writer) { fmt.Fprint(w, section) })
			return nil
		},
	}
}

func schemaCmd(s *session) *cobra.Command {
	c := sqlSchemaCommand(func(cmd *cobra.Command, args []string) error {
		graph, _ := cmd.Flags().GetBool("graph")
		src := lo.Ternary(graph, contract.GraphSchema, contract.ManifestSchema)
		fmt.Fprint(s.env.Stdout, lineEnded(string(src)))
		return nil
	})
	c.Flags().Bool("graph", false, "print graph.schema.json instead")
	return c
}

func (s *session) printDeployedCrons(org, app string, fns []api.Function) error {
	entries := deployedCrons(fns)
	s.printer.Result(map[string]any{"org": org, "app": app, "source": "deployed", "functions": entries}, func(w io.Writer) {
		s.printTabled(w, deployedCronsView(localZone(), org, app, entries))
	})
	return nil
}

func (s *session) listCrons() error {
	if org, app, err := s.target(); err == nil {
		if client, _, err := s.client(); err == nil {
			fns, err := client.ListFunctions(s.ctx, org, app)
			if err != nil {
				return wrap(err)
			}
			return s.printDeployedCrons(org, app, fns)
		}
	}
	return s.listDeclaredCrons()
}

func (s *session) listDeclaredCrons() error {
	m, err := loadManifest(s.env.Dir)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	declared := declaredCrons(m.Functions)
	zones := lo.SliceToMap(declared, func(e cronEntry) (string, *time.Location) { return e.TZ, zoneOrUTC(e.TZ) })
	entries := withAllRuns(declared, zones, now)
	s.printer.Result(map[string]any{"source": "whisk.yaml", "functions": entries}, func(w io.Writer) {
		s.printTabled(w, declaredCronsView(localZone(), entries))
	})
	return nil
}

func zoneOrUTC(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func cronCmd(s *session) *cobra.Command {
	cron := cronCommand()
	list := cronListCommand(func(cmd *cobra.Command, args []string) error { return s.listCrons() })
	run := &cobra.Command{
		Use:   "run <function>",
		Short: "Start one run of a cron function now, as its schedule would; prints the run to follow",
		Example: `  whisk cron run nightly-margin           check a cron function right after a deploy
  whisk runs show <id>                    then follow the run it prints`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			r, err := api.Call(s.ctx, client, endpoints.RunCron, org, app, args[0])
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "function": args[0], "run": r}, func(w io.Writer) {
				fmt.Fprintln(w, cronRunStarted(args[0], r))
			})
			return nil
		},
	}
	cron.AddCommand(list, run)
	return cron
}

func loadManifest(dir string) (manifest.Manifest, error) {
	src, err := os.ReadFile(filepath.Join(dir, "whisk.yaml"))
	if err != nil {
		return manifest.Manifest{}, noManifestHere(dir)
	}
	m, err := manifest.Parse(src)
	ps, _ := stderrors.AsType[manifest.Problems](err)
	return manifestRead(m, ps, err)
}
