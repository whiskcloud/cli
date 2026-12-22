//purity:shell

package whisk

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func moveCmd(s *session) *cobra.Command {
	c := moveCommand(func(cmd *cobra.Command, args []string) error {
		to, _ := cmd.Flags().GetString("to")
		noWait, _ := cmd.Flags().GetBool("no-wait")
		undo, _ := cmd.Flags().GetBool("undo")
		return s.moveApp(args, to, noWait, undo)
	})
	c.Flags().String("to", "", "the business the app moves to, by slug")
	c.Flags().Bool("no-wait", false, "print the move's page instead of following it")
	c.Flags().Bool("undo", false, "move the app back to the business its last move took it from")
	return c
}

type appMoving struct {
	client  *api.Client
	org     string
	app     api.App
	started api.AppMove
}

func (s *session) moveApp(args []string, to string, noWait, undo bool) error {
	mv, err := s.startMove(args, to, undo)
	if err != nil {
		return err
	}
	return s.reportMove(mv, noWait)
}

func (s *session) startMove(args []string, to string, undo bool) (appMoving, error) {
	if refused := moveFlagsRefusal(to, undo); refused != nil {
		return appMoving{}, refused
	}
	refs, err := parseAppRefs(args, s.org)
	if err != nil {
		return appMoving{}, err
	}
	org := refs[0].org
	client, _, err := s.client()
	if err != nil {
		return appMoving{}, err
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, refs[0].app)
	if err != nil {
		return appMoving{}, wrap(err)
	}
	target, err := s.moveTarget(client, org, a.ID, to, undo)
	if err != nil {
		return appMoving{}, err
	}
	started, err := client.MoveApp(s.ctx, org, a.ID, target)
	refused := refusedAgentCall(err)
	if refused {
		return appMoving{}, needsHumanMove(s.dashboard(), org, a.Slug, a.ID, target)
	}
	if err != nil {
		return appMoving{}, wrap(err)
	}
	return appMoving{client: client, org: org, app: a, started: started}, nil
}

func (s *session) reportMove(mv appMoving, noWait bool) error {
	page := movePage(s.dashboard(), mv.org, mv.app.ID)
	m, err := s.movedTo(mv.client, mv.org, mv.app.ID, mv.started, noWait)
	if err != nil {
		return wrap(err)
	}
	if err := moveFailure(m, page); err != nil {
		return err
	}
	s.printer.Result(map[string]any{"org": mv.org, "app": mv.app.Slug, "move": m, "url": page}, func(w io.Writer) {
		for _, line := range moveLines(m, page) {
			fmt.Fprintln(w, line)
		}
	})
	return nil
}

func refusedAgentCall(err error) bool {
	var ae *api.Error
	return errors.As(err, &ae) && refusedAsAgent(ae)
}

func (s *session) moveTarget(client *api.Client, org, appID, to string, undo bool) (string, error) {
	if undo {
		return lastMoveFrom(s.ctx, client, org, appID)
	}
	return to, nil
}

func (s *session) movedTo(client *api.Client, org, appID string, started api.AppMove, noWait bool) (api.AppMove, error) {
	if noWait {
		return started, nil
	}
	return followMove(s.ctx, client, org, appID, s.env.Stderr, movePoll)
}

func lastMoveFrom(ctx context.Context, client *api.Client, org, appID string) (string, error) {
	last, err := client.GetMove(ctx, org, appID)
	if err != nil {
		return "", wrap(err)
	}
	return moveBackTo(last, org)
}
