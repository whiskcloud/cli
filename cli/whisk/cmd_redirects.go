package whisk

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/redirects"
)

func redirectsCommand() *cobra.Command {
	return &cobra.Command{Use: "redirects", Short: "Old addresses the edge redirects (whisk.yaml redirects and redirects_file)"}
}

func redirectsCheckCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "Check the redirects as the push will, and list chains",
		Long: `Reads whisk.yaml's redirects and the file redirects_file names, and checks them together as the
push does: each line, duplicates, loops and the limit of 10,000. Exit 3 when one is wrong. A chain
(a rule whose target another rule redirects again) is listed but does not fail: point the first
rule straight at the final address.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func redirectsTestCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "test <path or URL>",
		Short: "Show what the edge answers a request for an old address",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func redirectsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the redirects live in production, and the domains that redirect",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func splitTarget(arg string, parsed *url.URL, parseErr error) (string, string) {
	if parseErr == nil && parsed.Scheme != "" {
		return lo.CoalesceOrEmpty(parsed.Path, "/"), parsed.RawQuery
	}
	p, q, _ := strings.Cut(arg, "?")
	return unescapedPath(rooted(p)), q
}

func rooted(p string) string {
	if !strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}

func unescapedPath(p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		return u
	}
	return p
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return orDash(sha)
}

func redirectsRefused(findings []doctor.Finding) *output.Error {
	return &output.Error{
		Code:    "DOCTOR_FAILED",
		Message: strconv.Itoa(len(findings)) + " error(s) in the redirects must be fixed before deploying.",
		Fix:     "Fix each finding (details.findings, or the list above; the fix says how).",
		Docs:    output.New("DOCTOR_FAILED", "", "", nil).Docs,
		Details: map[string]any{"findings": findings},
		Exit:    output.ExitValidation,
	}
}

func matchedBlocks(status int, location, file string, line int) []reportBlock {
	if status == 410 {
		return []reportBlock{{Text: fmt.Sprintf("410 Gone, by %s line %d.", file, line)}}
	}
	return []reportBlock{{Text: fmt.Sprintf("%d to %s, by %s line %d.", status, location, file, line)}}
}

func liveRules(content any) []redirects.Rule {
	raw, err := json.Marshal(content)
	if err != nil {
		return []redirects.Rule{}
	}
	return orEmpty(decodedRules(raw))
}

func decodedRules(raw []byte) []redirects.Rule {
	var live []redirects.Rule
	_ = json.Unmarshal(raw, &live)
	return live
}

func redirectingDomains(all []api.Domain) []map[string]string {
	return lo.FilterMap(all, func(d api.Domain, _ int) (map[string]string, bool) {
		return map[string]string{"hostname": d.Hostname, "redirect_to": d.RedirectTo}, d.RedirectTo != ""
	})
}

func ruleTable(rows [][]string) []reportBlock {
	if len(rows) == 0 {
		return nil
	}
	return []reportBlock{{Header: []string{"FROM", "TO", "STATUS", "QUERY"}, Rows: rows}}
}

func liveRedirectBlocks(live []redirects.Rule, commit string, domains []map[string]string) []reportBlock {
	rows := lo.Map(live, func(r redirects.Rule, _ int) []string {
		n := r.Normal()
		return []string{n.From, orDash(n.To), strconv.Itoa(n.Status), n.Query}
	})
	return slices.Concat(
		[]reportBlock{{Text: fmt.Sprintf("%d redirects live, from commit %s.", len(live), shortSHA(commit))}},
		ruleTable(rows),
		lo.Map(domains, func(d map[string]string, _ int) reportBlock {
			return reportBlock{Text: fmt.Sprintf("%s redirects to %s.", d["hostname"], d["redirect_to"])}
		}),
	)
}
