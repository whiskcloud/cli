//purity:shell

package main

import (
	"context"
	"errors"
	"time"

	"github.com/inngest/inngestgo"
	"github.com/inngest/inngestgo/step"
)

func registerFunctions(client inngestgo.Client, db *DB) error {
	if err := registerNightlySummary(client, db); err != nil {
		return err
	}
	if err := registerCanaryEvent(client, db); err != nil {
		return err
	}
	return registerCanaryApproval(client, db)
}

func registerNightlySummary(client inngestgo.Client, db *DB) error {
	_, err := inngestgo.CreateFunction(client, inngestgo.FunctionOpts{ID: "nightly-summary"}, inngestgo.CronTrigger("7 6 * * *"),
		func(ctx context.Context, in inngestgo.Input[any]) (any, error) {
			total, err := step.Run(ctx, "count-notes", func(ctx context.Context) (int, error) { return db.CountNotes(ctx, systemCaller) })
			if err != nil {
				return nil, err
			}
			day := time.Now().UTC().Format("2006-01-02")
			return step.Run(ctx, "record-summary", func(ctx context.Context) (Recorded, error) {
				return db.RecordEvent(ctx, "summary:"+day, "summary", map[string]any{"day": day, "notes": total}, false)
			})
		})
	return err
}

func registerCanaryEvent(client inngestgo.Client, db *DB) error {
	_, err := inngestgo.CreateFunction(client, inngestgo.FunctionOpts{ID: "canary-event", Retries: inngestgo.IntPtr(3)}, inngestgo.EventTrigger("canary.event", nil),
		func(ctx context.Context, in inngestgo.Input[map[string]any]) (any, error) {
			data, err := step.Run(ctx, "receive", func(ctx context.Context) (map[string]any, error) {
				return merged(map[string]any{"run_id": in.InputCtx.RunID}, in.Event.Data), nil
			})
			if err != nil {
				return nil, err
			}
			result, err := step.Run(ctx, "compute", func(ctx context.Context) (map[string]any, error) {
				fail, _ := data["fail"].(bool)
				if fail {
					return nil, errors.New("canary.event asked to fail")
				}
				return merged(data, map[string]any{"sum": sumNumbers(data["numbers"])}), nil
			})
			if err != nil {
				return nil, err
			}
			return step.Run(ctx, "record", func(ctx context.Context) (Recorded, error) {
				return db.RecordEvent(ctx, in.InputCtx.RunID, "run", result, false)
			})
		})
	return err
}

func registerCanaryApproval(client inngestgo.Client, db *DB) error {
	_, err := inngestgo.CreateFunction(client, inngestgo.FunctionOpts{ID: "canary-approval"}, inngestgo.EventTrigger("canary.approval", nil),
		func(ctx context.Context, in inngestgo.Input[map[string]any]) (any, error) {
			runID := in.InputCtx.RunID
			decision, err := approval(ctx, runID, "request-approval", ApprovalRequest{To: "owner", Title: "Canary approval for run " + runID, Data: in.Event.Data})
			if err != nil {
				return nil, err
			}
			switch decision.Decision {
			case "approved":
				return step.Run(ctx, "record-decision", func(ctx context.Context) (Recorded, error) {
					payload := map[string]any{"approval_id": decision.ApprovalID, "decision": decision.Decision, "actor": decision.Actor, "at": decision.At, "note": decision.Note}
					return db.RecordEvent(ctx, runID+":decision", "approval", merged(payload, in.Event.Data), false)
				})
			}
			return step.Run(ctx, "notify-rejection", func(ctx context.Context) (string, error) {
				logger.Info("approval not granted", "run_id", runID, "decision", decision.Decision)
				return decision.Decision, nil
			})
		})
	return err
}
