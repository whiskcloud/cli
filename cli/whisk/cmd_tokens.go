package whisk

import (
	"fmt"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func tokensView(loc *time.Location, all []api.Token) tabledText {
	if len(all) == 0 {
		return tabledText{Before: "No live tokens. whisk login mints one; whisk agent-token create mints one for CI.\n"}
	}
	rows := lo.Map(all, func(t api.Token, _ int) []string {
		return []string{t.ID, t.Kind, orDash(t.Label), strings.Join(t.Scopes, ","), inZone(loc, t.LastUsedAt), inZone(loc, t.ExpiresAt)}
	})
	return tabledText{Header: []string{"ID", "KIND", "LABEL", "SCOPES", "LAST USED", "EXPIRES"}, Rows: rows}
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

func agentTokenRootCommand() *cobra.Command {
	return &cobra.Command{Use: "agent-token", Short: "Agent tokens for CI or a second agent"}
}

func agentTokenCreateCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "create --label \"claude on laptop\" [--scopes deploy,logs:read,secrets:declare]",
		Short: "Mint an agent token acting for you; its value is shown once",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func tokensCommand() *cobra.Command {
	return &cobra.Command{Use: "tokens", Short: "The org's agent and deploy tokens"}
}

func tokensListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List live tokens: kind, label, scopes, last use, expiry (never their values)",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}
