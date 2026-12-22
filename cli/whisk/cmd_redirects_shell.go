//purity:shell

package whisk

import (
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/redirects"
)

func redirectsCmd(s *session) *cobra.Command {
	cmd := redirectsCommand()

	check := redirectsCheckCommand(s.checkRedirects)
	test := redirectsTestSub(s)
	list := redirectsListCommand(s.listLiveRedirects)
	cmd.AddCommand(check, test, list)
	return cmd
}

func (s *session) checkRedirects(cmd *cobra.Command, args []string) error {
	set, err := s.loadRedirects()
	if err != nil {
		return err
	}
	chains := set.Chains()
	s.printer.Result(map[string]any{"ok": true, "rules": len(set.Rules), "limit": redirects.MaxRules, "chains": nonNil(chains)}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("%d redirects, at most %d.", len(set.Rules), redirects.MaxRules)}})
		s.printChains(w, len(chains) > 0, chains)
	})
	return nil
}

func redirectsTestSub(s *session) *cobra.Command {
	test := redirectsTestCommand(s.testRedirect)
	test.Flags().String("method", "GET", "the request's method: a 301 or 302 answers anything but GET and HEAD with 308 or 307")
	return test
}

func (s *session) testRedirect(cmd *cobra.Command, args []string) error {
	set, err := s.loadRedirects()
	if err != nil {
		return err
	}
	parsed, parseErr := url.Parse(args[0])
	path, query := splitTarget(args[0], parsed, parseErr)
	a, ok := redirects.Compile(set.Rules).Match(path, query, "")
	if !ok {
		s.printer.Result(map[string]any{"path": path, "query": query, "matched": false}, func(w io.Writer) {
			s.printBlocks(w, []reportBlock{{Text: "No redirect: the app answers " + args[0] + "."}})
		})
		return nil
	}
	status := redirects.ForMethod(a.Status, strings.ToUpper(flagText(cmd, "method")))
	rule := map[string]any{"from": set.Rules[a.Rule].From, "file": set.File[a.Rule], "line": set.Line[a.Rule]}
	s.printer.Result(map[string]any{"path": path, "query": query, "matched": true, "status": status, "location": a.Location, "rule": rule}, func(w io.Writer) {
		s.printBlocks(w, matchedBlocks(status, a.Location, set.File[a.Rule], set.Line[a.Rule]))
	})
	return nil
}

func (s *session) listLiveRedirects(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	m, err := api.Call(s.ctx, client, endpoints.GetManifest, org, app)
	if err != nil {
		return wrap(err)
	}
	live := liveRules(m.Content["redirects"])
	all, err := api.All(s.ctx, client, endpoints.ListDomains, org, app)
	if err != nil {
		return wrap(err)
	}
	domains := redirectingDomains(all)
	s.printer.Result(map[string]any{"org": org, "app": app, "commit": m.CommitSHA, "rules": live, "domains": domains}, func(w io.Writer) { s.printBlocks(w, liveRedirectBlocks(live, m.CommitSHA, domains)) })
	return nil
}

func (s *session) loadRedirects() (doctor.RedirectSet, error) {
	set, findings, err := doctor.LoadRedirects(s.ctx, s.env.Dir)
	if err != nil {
		return set, err
	}
	broken := len(findings) > 0
	if broken {
		s.listFindings(findings)
		return set, redirectsRefused(findings)
	}
	return set, nil
}

func (s *session) listFindings(findings []doctor.Finding) {
	machine := s.printer.JSON
	if !machine {
		printReport(s.printer, s.env.Stdout, doctor.Report{Findings: findings})
	}
}

func (s *session) printChains(w io.Writer, chained bool, chains []doctor.Finding) {
	if chained {
		printReport(s.printer, w, doctor.Report{Findings: chains, Warnings: len(chains)})
	}
}
