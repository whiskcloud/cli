//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func agentTokenCommand(run func(*cobra.Command, []string) error) (*cobra.Command, *cobra.Command) {
	root := agentTokenRootCommand()
	create := agentTokenCreateCommand(run)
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

func tokensCmd(s *session) *cobra.Command {
	tokens := tokensCommand()

	list := tokensListCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		all, err := api.All(s.ctx, client, endpoints.ListTokens, org)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "tokens": all}, func(w io.Writer) {
			s.printTabled(w, tokensView(localZone(), all))
		})
		return nil
	})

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
