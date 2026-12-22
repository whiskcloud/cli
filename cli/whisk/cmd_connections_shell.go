//purity:shell

package whisk

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/connect"
	"github.com/whisk-run/contract/endpoints"
)

func connectionsCmd(s *session) *cobra.Command {
	connections := connectionsCommand()
	connections.AddCommand(connectionsListCmd(s), connectionsShowCmd(s), connectionsGrantCmd(s), connectionsPauseCmd(s), connectionsLimitCmd(s))
	return connections
}

func connectionsListCmd(s *session) *cobra.Command {
	return connectionsListCommand(func(*cobra.Command, []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		all, err := api.All(s.ctx, client, endpoints.ListConnections, org, app)
		if err != nil {
			return wrap(err)
		}
		url := connectionsURL(s.dashboard(), org, app)
		s.printer.Result(map[string]any{"org": org, "app": app, "connections": all, "url": url}, func(w io.Writer) {
			s.printBlocks(w, connectionListBlocks(all, url))
		})
		return nil
	})
}

func connectionsShowCmd(s *session) *cobra.Command {
	return connectionsShowCommand(func(_ *cobra.Command, args []string) error { return s.showConnection(args[0]) })
}

func (s *session) showConnection(name string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListConnections, org, app)
	if err != nil {
		return wrap(err)
	}
	c, ok := findConnection(all, name)
	if !ok {
		return connectionNotFound(org, app, name)
	}
	page := connectionPage{Secrets: secretsURL(s.dashboard(), org, app), Grants: connectionsURL(s.dashboard(), org, app)}
	s.printer.Result(map[string]any{"org": org, "app": app, "connection": c, "url": page.Grants}, func(w io.Writer) {
		s.printBlocks(w, connectionBlocks(s.printer, c, page, time.Local))
	})
	return nil
}

func connectionsGrantCmd(s *session) *cobra.Command {
	return connectionsGrantCommand(func(cmd *cobra.Command, args []string) error { return grantRun(s, args[0]) })
}

func grantRun(s *session, name string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	elsewhere, err := keysElsewhere(s.ctx, client, org, app, name)
	if err != nil {
		return wrap(err)
	}
	return grantBlock(name, org, app, connectionURL(s.dashboard(), org, app, name), elsewhere)
}

func keysElsewhere(ctx context.Context, client *api.Client, org, app, name string) (map[string][]string, error) {
	all, err := api.All(ctx, client, endpoints.ListConnections, org, app)
	if err != nil {
		return nil, err
	}
	c, _ := findConnection(all, name)
	return c.Elsewhere, nil
}

func connectionsPauseCmd(s *session) *cobra.Command {
	pause := connectionsPauseCommand(func(cmd *cobra.Command, args []string) error {
		all, _ := cmd.Flags().GetBool("all")
		env, _ := cmd.Flags().GetString("env")
		name, environment, err := pausePlan(args, all, env)
		if err != nil {
			return err
		}
		if all {
			return s.pauseEveryConnection()
		}
		return s.pauseConnection(name, environment)
	})
	pause.Flags().String("env", "", "production or previews (default: every environment)")
	pause.Flags().Bool("all", false, "pause every connection of every app in the business")
	return pause
}

func (s *session) pauseEveryConnection() error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	out, err := api.Call(s.ctx, client, endpoints.PauseOrgConnections, org)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "all": true, "changed": out.Changed}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: pauseSentence("", "", out.Changed)}})
	})
	return nil
}

func (s *session) pauseConnection(name string, environment apitypes.ConnectionEnvironment) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	out, err := client.PauseConnection(s.ctx, org, app, name, environment)
	if err != nil {
		return wrap(err)
	}
	url := connectionsURL(s.dashboard(), org, app)
	s.printer.Result(map[string]any{"org": org, "app": app, "name": name, "environment": string(environment), "changed": out.Changed, "url": url}, func(w io.Writer) {
		s.printBlocks(w, pauseBlocks(name, environment, out.Changed, url))
	})
	return nil
}

func connectionsLimitCmd(s *session) *cobra.Command {
	limit := connectionsLimitCommand(func(cmd *cobra.Command, args []string) error {
		number := func(name string) int { v, _ := cmd.Flags().GetInt(name); return v }
		money := func(name string) float64 { v, _ := cmd.Flags().GetFloat64(name); return v }
		env, _ := cmd.Flags().GetString("env")
		lim := connect.SpendCap{PerDay: money("per-day"), PerWeek: money("per-week"), PerMonth: money("per-month"), Total: money("total")}
		calls := apitypes.ConnectionLimitsRequest{LimitPerMinute: number("calls-per-minute"), LimitPerDay: number("calls-per-day")}
		return s.limitConnection(args[0], env, lim, calls)
	})
	limit.Flags().Int("calls-per-minute", 0, "calls a minute, 1 to 1,000")
	limit.Flags().Int("calls-per-day", 0, "calls a day (UTC), 1 to 1,000,000")
	limit.Flags().Float64("per-day", 0, "AI spending: US dollars a day (UTC)")
	limit.Flags().Float64("per-week", 0, "AI spending: US dollars a week, from Monday (UTC)")
	limit.Flags().Float64("per-month", 0, "AI spending: US dollars a month (UTC)")
	limit.Flags().Float64("total", 0, "AI spending: US dollars in all")
	limit.Flags().String("env", "production", "production or previews")
	return limit
}

func (s *session) limitConnection(name, env string, lim connect.SpendCap, calls apitypes.ConnectionLimitsRequest) error {
	spend := lim != (connect.SpendCap{})
	environment, err := limitPlan(lim, spend, calls.LimitPerMinute, calls.LimitPerDay, env)
	if err != nil {
		return err
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	called, callErr := s.setCallLimits(setsCallLimits(calls), client, org, app, name, environment, calls)
	if callErr != nil {
		return wrap(callErr)
	}
	spent, spendErr := s.setSpendCap(spend, client, org, app, name, environment, lim)
	if spendErr != nil {
		return wrap(spendErr)
	}
	result := lo.Assign(map[string]any{"org": org, "app": app, "name": name, "environment": string(environment)}, called.Fields, spent.Fields)
	s.printer.Result(result, func(w io.Writer) {
		for _, line := range slices.Concat(called.Sentences, spent.Sentences) {
			s.printBlocks(w, []reportBlock{{Text: line}})
		}
	})
	return nil
}

func (s *session) setCallLimits(wanted bool, client *api.Client, org, app, name string, env apitypes.ConnectionEnvironment, calls apitypes.ConnectionLimitsRequest) (limitChange, error) {
	if !wanted {
		return limitChange{}, nil
	}
	req := apitypes.ConnectionLimitsRequest{Environment: env, LimitPerMinute: calls.LimitPerMinute, LimitPerDay: calls.LimitPerDay}
	out, err := api.Send(s.ctx, client, endpoints.SetConnectionLimits, req, org, app, name)
	if err != nil {
		return limitChange{}, err
	}
	return callLimitChange(name, env, out), nil
}

func (s *session) setSpendCap(wanted bool, client *api.Client, org, app, name string, env apitypes.ConnectionEnvironment, lim connect.SpendCap) (limitChange, error) {
	if !wanted {
		return limitChange{}, nil
	}
	out, err := api.Send(s.ctx, client, endpoints.SetSpendCap, apitypes.SpendCapRequest{Environment: env, SpendCap: lim}, org, app, name)
	if err != nil {
		return limitChange{}, err
	}
	return spendCapChange(name, env, lim, out), nil
}
