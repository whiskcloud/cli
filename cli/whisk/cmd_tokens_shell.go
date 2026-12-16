//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

func agentTokenCommand(run func(*cobra.Command, []string) error) (*cobra.Command, *cobra.Command) {
	root := &cobra.Command{Use: "agent-token", Short: "Agent tokens for CI or a second agent"}
	create := &cobra.Command{
		Use:   "create --label \"claude on laptop\" [--scopes deploy,logs:read,secrets:declare]",
		Short: "Mint an agent token acting for you; its value is shown once",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
	root.AddCommand(create)
	return root, create
}

func agentTokenCmd(s *session) *cobra.Command {
	root, create := agentTokenCommand(func(cmd *cobra.Command, _ []string) error {
		label, _ := cmd.Flags().GetString("label")
		scopes, _ := cmd.Flags().GetStringSlice("scopes")
		return s.createAgentToken(label, scopes)
	})
	create.Flags().String("label", "", "what the token is for")
	create.Flags().StringSlice("scopes", nil, "grant scopes from deploy, logs:read, secrets:declare; all three when omitted")
	return root
}

func (s *session) createAgentToken(label string, scopes []string) error {
	if refused := tokenLabelProblem(label); refused != nil {
		return refused
	}
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	t, err := client.CreateAgentToken(s.ctx, org, label, scopes)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "token": t.Token, "value": t.Value}, func(w io.Writer) {
		for _, line := range agentTokenLines(t.Token.ID, t.Token.Label, t.Value, t.Token.Scopes) {
			fmt.Fprintln(w, line)
		}
	})
	return nil
}
