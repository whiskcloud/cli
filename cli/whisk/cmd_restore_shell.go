//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

func restoreCmd(s *session) *cobra.Command {
	c := restoreCommand(func(cmd *cobra.Command, args []string) error {
		text := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
		on := func(name string) bool { v, _ := cmd.Flags().GetBool(name); return v }
		return s.restore(restoreOptions{At: text("at"), Before: text("before"), Environment: text("env"), Swap: on("swap"), Wait: on("wait")})
	})
	c.Flags().String("at", "", "the moment to restore to: RFC 3339, or a duration ago (2h, 3d)")
	c.Flags().String("before", "", "a deploy: restore to just before its migration")
	c.Flags().Bool("swap", false, "make the restored database the live one")
	c.Flags().String("env", "", "the environment; production when omitted")
	c.Flags().Bool("wait", false, "follow the restore until it is done or failed")

	show := restoreShowCommand(func(cmd *cobra.Command, args []string) error {
		wait, _ := cmd.Flags().GetBool("wait")
		return s.showRestore(args[0], wait)
	})
	show.Flags().Bool("wait", false, "follow the restore until it is done or failed")

	list := restoreListCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		rs, err := client.ListRestores(s.ctx, org, app)
		if err != nil {
			return wrap(err)
		}
		listed := orEmpty(rs)
		s.printer.Result(map[string]any{"org": org, "app": app, "restores": listed}, func(w io.Writer) { s.printBlocks(w, restoreListBlocks(listed)) })
		return nil
	})
	c.AddCommand(show, list, restoreDiscardCmd(s), restoreFilesCmd(s))
	return c
}

func restoreDiscardCmd(s *session) *cobra.Command {
	return restoreDiscardCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		r, err := client.DiscardRestore(s.ctx, org, app, args[0])
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "restore": r}, func(w io.Writer) {
			fmt.Fprintf(w, "Discarded %s, the copy restore %s made. The live database is untouched.\n", r.TargetDatabase, r.ID)
		})
		return nil
	})
}

func restoreFilesCmd(s *session) *cobra.Command {
	c := restoreFilesCommand(func(cmd *cobra.Command, args []string) error {
		since, _ := cmd.Flags().GetString("since")
		prefix, _ := cmd.Flags().GetString("prefix")
		parsed, parseErr := parseSince(localZone(), since, time.Now())
		at, err := filesSince(since, parsed, parseErr)
		if err != nil {
			return err
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		r, err := client.RestoreFiles(s.ctx, org, app, at, prefix)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "files": r}, func(w io.Writer) { fmt.Fprintln(w, filesRestoredLine(r)) })
		return nil
	})
	c.Flags().String("since", "", "put back what was deleted at or after this: RFC 3339, or a duration ago (2h, 3d)")
	c.Flags().String("prefix", "", "only the keys under this path, as the app names them")
	return c
}

func (s *session) restore(o restoreOptions) error {
	parsed, parseErr := parseSince(localZone(), o.At, time.Now())
	at, err := restoreTo(o.At, o.Before, parsed, parseErr)
	if err != nil {
		return err
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	byDeploy := o.Before != ""
	started, startErr := startRestore(s.ctx, client, org, app, o.Environment, at, byDeploy, o.Before, o.Swap)
	if startErr != nil {
		return wrap(startErr)
	}
	follow := o.Wait && !restoreEnded(started.Status)
	r, followErr := s.followedRestore(follow, client, org, app, started)
	if followErr != nil {
		return wrap(followErr)
	}
	return s.restoreResult(org, app, r, restoreBlocks(r))
}

func (s *session) followedRestore(follow bool, client *api.Client, org, app string, started api.Restore) (api.Restore, error) {
	if !follow {
		return started, nil
	}
	return followRestore(s.ctx, client, org, app, started.ID, s.env.Stderr, restorePoll)
}

func (s *session) restoreResult(org, app string, r api.Restore, blocks []reportBlock) error {
	failed := r.Status == "failed"
	if failed {
		return restoreFailed(r)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "restore": r}, func(w io.Writer) { s.printBlocks(w, blocks) })
	return nil
}

func (s *session) showRestore(id string, wait bool) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	r, err := s.restoreRead(wait, client, org, app, id)
	if err != nil {
		return wrap(err)
	}
	return s.restoreResult(org, app, r, []reportBlock{{Text: restoreText(r)}})
}

func (s *session) restoreRead(wait bool, client *api.Client, org, app, id string) (api.Restore, error) {
	if wait {
		return followRestore(s.ctx, client, org, app, id, s.env.Stderr, restorePoll)
	}
	return client.GetRestore(s.ctx, org, app, id)
}

func startRestore(ctx context.Context, client *api.Client, org, app, environment string, at time.Time, byDeploy bool, before string, swap bool) (api.Restore, error) {
	if byDeploy {
		return client.RestoreBefore(ctx, org, app, environment, before, swap)
	}
	return client.RestoreDatabase(ctx, org, app, environment, at, swap)
}
