//purity:shell

package whisk

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/custom"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/safefile"
)

func changesCmd(s *session) *cobra.Command {
	c := changesCommand(func(*cobra.Command, []string) error {
		ch, err := s.forkChanges("whisk changes")
		if err != nil {
			return err
		}
		s.printer.Result(changesResult(ch), func(w io.Writer) {
			for _, line := range changesLines(ch, s.printer) {
				fmt.Fprintln(w, line)
			}
		})
		return nil
	})
	c.AddCommand(changesDraftCmd(s))
	return c
}

func changesDraftCmd(s *session) *cobra.Command {
	c := changesDraftCommand(func(cmd *cobra.Command, args []string) error {
		asked, _ := cmd.Flags().GetString("asked")
		checks, _ := cmd.Flags().GetStringArray("check")
		return s.runChangesDraft(args[0], asked, checks)
	})
	c.Flags().String("asked", "", "what the business asked for, in its own plain words")
	c.Flags().StringArray("check", nil, "a test that proves the change works, from the code's root (repeat for more)")
	return c
}

func (s *session) forkChanges(command string) (doctor.Changes, error) {
	ch, err := doctor.ReadChanges(s.ctx, s.env.Dir)
	if err != nil {
		return ch, err
	}
	if refused := forkVerdict(ch, command); refused != nil {
		return ch, refused
	}
	return ch, nil
}

func (s *session) checkIssueOf(p string) string {
	info, err := os.Stat(filepath.Join(s.env.Dir, filepath.FromSlash(p)))
	isFile := err == nil && info.Mode().IsRegular()
	return checkIssue(p, isFile)
}

func (s *session) runChangesDraft(name, rawAsked string, checks []string) error {
	issues := lo.Map(checks, func(c string, _ int) string { return s.checkIssueOf(c) })
	asked, refused := draftRequest(name, rawAsked, checks, issues)
	if refused != nil {
		return refused
	}
	ch, err := s.forkChanges("whisk changes")
	if err != nil {
		return err
	}
	file := custom.RecordPath(name)
	c, unplanned := planDraft(name, asked, checks, findChange(ch.Changes, name), ch.Uncovered, ch.Problems[file], ch.Fork.Release)
	if unplanned != nil {
		return unplanned
	}
	src, err := recordYAML(c)
	if err != nil {
		return err
	}
	if err := safefile.Write(s.env.Dir, file, src, 0o644); err != nil {
		return err
	}
	sql := whiskSQLOf(ch.Uncovered)
	s.printer.Result(draftResult(file, c, ch.Uncovered, sql), func(w io.Writer) {
		for _, line := range draftSummary(file, c, sql) {
			fmt.Fprintln(w, line)
		}
	})
	return nil
}

func recordYAML(c custom.Change) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(struct {
		Asked   string   `yaml:"asked"`
		Touches []string `yaml:"touches"`
		Checks  []string `yaml:"checks"`
	}{c.Asked, nonNilStrings(c.Touches), nonNilStrings(c.Checks)}); err != nil {
		return b.Bytes(), err
	}
	err := enc.Close()
	return b.Bytes(), err
}
