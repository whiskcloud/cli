package whisk

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

var movePoll = 3 * time.Second

func refusedAsAgent(e *api.Error) bool {
	switch e.Code {
	case "FORBIDDEN_ROLE":
		token, _ := e.Details["token"].(string)
		return token != "" && token != "user"
	case "AGENT_CATEGORY":
		return e.Details["required"] == "human"
	}
	return false
}

func moveURL(dash, org, app, to string) string {
	return dash + "/o/" + url.PathEscape(org) + "/apps/" + url.PathEscape(app) + "/move?to=" + url.QueryEscape(to)
}

func movePage(dash, org, appID string) string {
	return dash + "/o/" + url.PathEscape(org) + "/moves/" + url.PathEscape(appID)
}

func needsHumanMove(dash, org, app, id, to string) *output.Error {
	link := moveURL(dash, org, app, to)
	return &output.Error{
		Code:    "NEEDS_HUMAN",
		Message: fmt.Sprintf("Moving %s/%s to %s needs a person who runs both businesses, signed in.", org, app, to),
		Fix:     "Ask an owner or admin of both to open " + link + ", check the new address and confirm. whisk apps move " + org + "/" + app + " --to " + to + " run by them follows it.",
		Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
		Details: map[string]any{"url": link, "reason": "move_app", "org": org, "app": app, "id": id, "to": to},
	}
}

func moveBackTo(m api.AppMove, org string) (string, error) {
	if m.Status != apitypes.AppMoveDone || m.To != org {
		return "", output.New("INVALID_REQUEST", "The app's last move did not bring it to "+org+", so there is nothing to undo.",
			"Name the business with --to instead.", map[string]any{"move": m.ID, "status": string(m.Status), "to": m.To})
	}
	return m.From, nil
}

func moveEnded(s apitypes.AppMoveStatus) bool {
	return s == apitypes.AppMoveDone || s == apitypes.AppMoveFailed || s == apitypes.AppMoveCancelled
}

func followLine(m api.AppMove) string {
	line := fmt.Sprintf("move: %s, %s", m.Status, m.Step)
	if m.Files != nil && m.Step == apitypes.MoveStepFiles && m.Files.Total > 0 {
		return line + fmt.Sprintf(", %d of %d files", m.Files.Done, m.Files.Total)
	}
	return line
}

func moveFailed(m api.AppMove, page string) error {
	details := map[string]any{"move": m.ID, "step": string(m.Step), "url": page}
	if m.Error == nil {
		return output.New("PLATFORM_UNAVAILABLE", "The move stopped at its "+string(m.Step)+" step without saying why.",
			"Open "+page+" and try it again; it carries on from that step.", details)
	}
	return &output.Error{Code: m.Error.Code, Message: m.Error.Message, Fix: m.Error.Fix + " The move's page: " + page + ".", Details: lo.Assign(details, m.Error.Details)}
}

func moveLines(m api.AppMove, page string) []string {
	switch m.Status {
	case apitypes.AppMoveDone:
		return slices.Concat([]string{fmt.Sprintf("Moved %s/%s to %s/%s: %s", m.From, m.App, m.To, m.NewApp, m.URL),
			m.OldURL + " now sends visitors there."}, lineIf("Some keys still need a value: "+m.SecretsURL, m.SecretsURL != ""))
	case apitypes.AppMoveCancelled:
		return []string{fmt.Sprintf("The move of %s/%s was cancelled; the app stays in %s.", m.From, m.App, m.From)}
	case apitypes.AppMoveQueued, apitypes.AppMoveRunning, apitypes.AppMoveFailed:
	}
	return []string{fmt.Sprintf("Moving %s/%s to %s (%s, %s). Follow it at %s", m.From, m.App, m.To, m.Status, m.Step, page)}
}

func moveFlagsRefusal(to string, undo bool) *output.Error {
	if (to == "") != !undo {
		return nil
	}
	return output.New("INVALID_REQUEST", "Name the business the app moves to, or move it back with --undo.", "Run whisk apps move <app> --to <business>, the business by its slug, or whisk apps move <app> --undo.", nil)
}

func moveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "move <app> --to <business>",
		Short: "Hand an app, with its data, files, keys and address, to another business you run",
		Long: `Hands the app (<app> in the current org, or <org>/<app>) to another business the same person
owns or administers, in place: it keeps its id, code with history, databases and backups,
uploaded files, secrets with their values, customers, connections, previews, deploys, custom
domains and address. It starts again there on the build it runs now, and the old address sends
visitors on to the new one. Members, team grants, links to other apps and a GitHub link stay
with the old business.

A person, signed in, moves an app. An agent's login moves one only between two of Whisk's own
businesses its person runs both of; for any other move it prints the link where the person does
(NEEDS_HUMAN, exit 2). Otherwise it starts the move and follows it until it is done or failed;
--no-wait prints the move's page instead.

--undo, in place of --to, moves the app back to the business its last move took it from: the
app named in the business it is in now. Within a week of the move nothing is copied back.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func moveFailure(m api.AppMove, page string) error {
	if m.Status != apitypes.AppMoveFailed {
		return nil
	}
	return moveFailed(m, page)
}

func refusedAgentCall(err error) bool {
	var ae *api.Error
	return errors.As(err, &ae) && refusedAsAgent(ae)
}
