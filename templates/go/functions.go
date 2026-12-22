//purity:shell

package main

import (
	"context"

	"github.com/inngest/inngestgo"
	"github.com/inngest/inngestgo/step"
)

func registerFunctions(client inngestgo.Client, db *DB) error {
	_, err := inngestgo.CreateFunction(client, inngestgo.FunctionOpts{ID: "note-added", Retries: inngestgo.IntPtr(3)}, inngestgo.EventTrigger("note.added", nil),
		func(ctx context.Context, in inngestgo.Input[map[string]any]) (any, error) {
			raw, _ := in.Event.Data["note_id"].(float64)
			id := int64(raw)
			words, err := step.Run(ctx, "count-words", func(ctx context.Context) (int, error) {
				note, ok, err := db.GetNote(ctx, systemCaller, id)
				if err != nil {
					return -1, err
				}
				return wordCount(note, ok), nil
			})
			if err != nil {
				return nil, err
			}
			switch words {
			case -1:
				return map[string]any{"note_id": id, "found": false}, nil
			}
			if _, err := step.Run(ctx, "save-count", func(ctx context.Context) (bool, error) { return true, db.SetWords(ctx, systemCaller, id, words) }); err != nil {
				return nil, err
			}
			return map[string]any{"note_id": id, "words": words}, nil
		})
	return err
}
