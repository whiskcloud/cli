package whisk

import (
	"fmt"
	"io"
	"strings"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/output"
)

func tokensCmd(s *session) *cobra.Command {
	tokens := &cobra.Command{Use: "tokens", Short: "The org's agent and deploy tokens"}

	list := &cobra.Command{
		Use:   "list",
		Short: "List live tokens: kind, label, scopes, last use, expiry (never their values)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			all, err := api.All(s.ctx, client, endpoints.ListTokens, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "tokens": all}, func(w io.Writer) {
				if len(all) == 0 {
					fmt.Fprintln(w, "No live tokens. whisk login mints one; whisk agent-token create mints one for CI.")
					return
				}
				rows := make([][]string, len(all))
				for i, t := range all {
					rows[i] = []string{t.ID, t.Kind, orDash(t.Label), strings.Join(t.Scopes, ","), when(t.LastUsedAt), when(t.ExpiresAt)}
				}
				s.printer.Table(w, []string{"ID", "KIND", "LABEL", "SCOPES", "LAST USED", "EXPIRES"}, rows)
			})
			return nil
		},
	}

	revoke := &cobra.Command{
		Use:   "revoke <id>",
		Short: "Revoke a token; every call with it fails from now on",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			if err := api.Exec(s.ctx, client, endpoints.RevokeToken, org, args[0]); err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "id": args[0], "revoked": true}, func(w io.Writer) {
				fmt.Fprintf(w, "Revoked %s.\n", args[0])
			})
			return nil
		},
	}

	tokens.AddCommand(list, revoke)
	return tokens
}

func tokenLabelProblem(label string) *output.Error {
	if strings.TrimSpace(label) != "" {
		return nil
	}
	return output.New("INVALID_REQUEST", "An agent token needs a label.", `Pass --label with what it is for, for example --label "github actions".`, nil)
}

func agentTokenLines(id, label, value string, scopes []string) []string {
	return []string{
		fmt.Sprintf("Agent token %s (%s), shown once:\n%s", id, label, value),
		fmt.Sprintf("Scopes: %s. Set it as WHISK_TOKEN where the agent runs; revoke it with whisk tokens revoke %s.", strings.Join(scopes, ", "), id),
	}
}
