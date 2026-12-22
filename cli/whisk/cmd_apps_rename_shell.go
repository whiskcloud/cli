//purity:shell

package whisk

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/endpoints"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/cli/scaffold"
)

func renameCmd(s *session) *cobra.Command {
	return renameCommand(func(_ *cobra.Command, args []string) error { return s.renameApp(args[0]) })
}

func (s *session) renameApp(raw string) error {
	next, refused := slugVerdict(raw)
	if refused != nil {
		return refused
	}
	org, ref, err := s.target()
	if err != nil {
		return err
	}
	client, _, err := s.client()
	if err != nil {
		return err
	}
	before, err := api.Call(s.ctx, client, endpoints.GetApp, org, ref)
	if err != nil {
		return wrap(err)
	}
	after, err := client.RenameApp(s.ctx, org, before.ID, next)
	if err != nil {
		return wrap(err)
	}
	renamed := after.Slug != before.Slug
	rebound, named, err := s.rebind(renamed, org, before.Slug, before.ID, after.Slug)
	if err != nil {
		return err
	}
	s.printer.Result(renameResult(org, before, after, rebound, named), func(w io.Writer) {
		for _, line := range renameSummary(org, before, after, rebound, named) {
			fmt.Fprintln(w, line)
		}
	})
	return nil
}

func (s *session) rebind(renamed bool, org, oldSlug, id, slug string) (bool, bool, error) {
	if !renamed {
		return false, false, nil
	}
	b, ok, err := config.LoadBinding(s.env.Dir)
	if err != nil {
		return false, false, err
	}
	next, rebind := rebindPlan(b, ok, org, oldSlug, id, slug)
	if !rebind {
		return false, false, nil
	}
	if err := config.SaveBinding(s.env.Dir, next); err != nil {
		return false, false, err
	}
	path, err := safefile.Inside(s.env.Dir, manifestPath)
	if err != nil {
		return true, false, err
	}
	src, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, false, nil
	}
	if err != nil {
		return true, false, err
	}
	out, changed := renameManifest(src, oldSlug, slug)
	if !changed {
		return true, false, nil
	}
	return true, true, safefile.Write(s.env.Dir, manifestPath, out, 0o644)
}

func renameManifest(src []byte, slug, next string) ([]byte, bool) {
	return renamedManifest(src, slug, scaffold.ManifestName(next))
}
