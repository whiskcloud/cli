//purity:shell

package whisk

import (
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/hostfiles"
	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/cli/scaffold"
	"github.com/whisk-run/cli/templates"
	"github.com/whisk-run/contract/manifest"
)

func initCmd(s *session) *cobra.Command {
	c := initCommand(func(cmd *cobra.Command, args []string) error {
		flags := cmd.Flags()
		template, _ := flags.GetString("template")
		name, _ := flags.GetString("name")
		noTemplate, _ := flags.GetBool("no-template")
		create, _ := flags.GetBool("create")
		return s.runInit(initFlags{template: template, name: name, noTemplate: noTemplate, create: create})
	})
	c.Flags().String("template", "", "copy a template into an empty directory: ts, py, go, next, astro, shop or site (the shop and site are downloaded)")
	c.Flags().String("name", "", "app slug (default: the directory name)")
	c.Flags().Bool("no-template", false, "never copy a template")
	c.Flags().Bool("create", false, "also create the app on the platform now and bind this directory; whisk deploy does it otherwise")
	c.Flags().Bool("no-create", false, "kept for older scripts; init creates nothing unless --create")
	_ = c.Flags().MarkHidden("no-create")
	return c
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *session) initTemplate(dir, template, slug string, step initAction) ([]string, error) {
	switch step {
	case initWriteTemplate:
		paths, err := s.writeTemplate(dir, template, slug)
		if err != nil {
			return nil, templateError(err, templates.List())
		}
		return paths, nil
	case initRefuseTemplate:
		code, _ := scaffold.CodeFiles(dir)
		return nil, templateRefusal(template, code)
	case initKeep:
	}
	return []string{}, nil
}

func (s *session) initManifest(dir, slug string, present bool) (hostfiles.Found, error) {
	if present {
		return hostfiles.Found{}, nil
	}
	files := scaffold.ListFiles(dir)
	read := func(p string) []byte { b, _ := os.ReadFile(filepath.Join(dir, p)); return b }
	host := hostfiles.Read(files, read)
	err := safefile.Write(dir, "whisk.yaml", []byte(scaffold.Manifest(slug, stack.Detect(files, read), host)), 0o644)
	return host, err
}

func initGraphs(dir string, fns []manifest.Function) ([]string, error) {
	wrote := []string{}
	for _, fn := range fns {
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(fn.Graph)))
		exists := err == nil
		if exists {
			continue
		}
		if err := writeExampleGraph(dir, fn); err != nil {
			return nil, err
		}
		wrote = append(wrote, fn.Graph)
	}
	return wrote, nil
}

func initGitignore(dir string) (string, bool, error) {
	existing, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	merged, note, write := gitignorePlan(string(existing))
	if write {
		return note, true, safefile.Write(dir, ".gitignore", []byte(merged), 0o644)
	}
	return note, false, nil
}

func initGitattributes(dir string) ([]string, error) {
	_, err := os.Lstat(filepath.Join(dir, ".gitattributes"))
	exists := err == nil
	if exists {
		return nil, nil
	}
	return []string{".gitattributes"}, safefile.Write(dir, ".gitattributes", []byte(scaffold.Gitattributes), 0o644)
}

func (s *session) runInit(f initFlags) error {
	dir := s.env.Dir
	slug, refusal := initSlug(f.name, filepath.Base(dir))
	if refusal != nil {
		return refusal
	}
	empty, err := scaffold.IsEmptyDir(dir)
	if err != nil {
		return err
	}
	had := fileExists(filepath.Join(dir, "whisk.yaml"))
	step := initStep(f.template, f.noTemplate, empty, had)
	templated, err := s.initTemplate(dir, f.template, slug, step)
	if err != nil {
		return err
	}
	present := manifestPresent(had, step)
	host, err := s.initManifest(dir, slug, present)
	if err != nil {
		return err
	}
	m, err := loadManifest(dir)
	if err != nil {
		return err
	}
	if mismatch := initNameMismatch(m.Name, slug, f.name); mismatch != nil {
		return mismatch
	}
	note, wroteGitignore, err := initGitignore(dir)
	if err != nil {
		return err
	}
	attributes, err := initGitattributes(dir)
	if err != nil {
		return err
	}
	graphs, err := initGraphs(dir, m.Functions)
	if err != nil {
		return err
	}
	wrote := initWrote(templated, !present, note, wroteGitignore, slices.Concat(attributes, graphs))
	kept := keptManifest(present, !present, templated)
	return s.createdInit(f, m.Name, wrote, kept, host)
}

func (s *session) createdInit(f initFlags, slug string, wrote, kept []string, host hostfiles.Found) error {
	dir := s.env.Dir
	result := initResult(slug, wrote, kept, host)
	binding, bound, _ := config.LoadBinding(dir)
	create := shouldCreate(f.create, bound)
	if create {
		return s.createAndBind(dir, slug, wrote, kept, host, result)
	}
	return s.finishInit(wrote, kept, host, nil, bound, binding, slug, initFinalResult(result, false, bound, binding))
}

func (s *session) createAndBind(dir, slug string, wrote, kept []string, host hostfiles.Found, result map[string]any) error {
	created, err := createApp(s, slug)
	if err != nil {
		if !s.printer.JSON {
			_, _ = io.WriteString(s.env.Stdout, wroteLine(wrote, slug))
		}
		return withInitResult(err, lo.Assign(result, map[string]any{"created": false}))
	}
	binding := config.Binding{Org: created.OrgSlug, App: created.Slug, API: s.cfg.API}
	if err := config.SaveBinding(dir, binding); err != nil {
		return err
	}
	bound := wroteWithBinding(wrote)
	return s.finishInit(bound, kept, host, &created, true, binding, slug, initFinalResult(initCreatedResult(result, bound, created), true, true, binding))
}

func (s *session) finishInit(wrote, kept []string, host hostfiles.Found, app *createdApp, bound bool, binding config.Binding, slug string, result map[string]any) error {
	s.printer.Result(result, func(w io.Writer) {
		_, _ = io.WriteString(w, initReport(wrote, kept, host, app, bound, binding, slug))
	})
	return nil
}
