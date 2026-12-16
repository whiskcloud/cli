//purity:shell

package whisk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run"
)

type partsUpload struct {
	id    string
	parts api.UploadParts
}

func resumeAttempt(ctx context.Context, client *api.Client, org, app string, st partsState, found bool) (api.UploadParts, error) {
	if found {
		return client.UploadPartsOf(ctx, org, app, st.ID, st.UploadID)
	}
	return api.UploadParts{}, nil
}

func freshPartsUpload(s *session, client *api.Client, org, app string, f uploadFile, visibility string, log io.Writer, say func(string, ...any), statePath string, modified time.Time) (partsUpload, error) {
	auth, err := client.AuthoriseUpload(s.ctx, org, app, f.name, f.contentType, visibility, f.size, true, copyNames(f.copies))
	if err != nil {
		return partsUpload{}, wrap(err)
	}
	if err := sendCopies(s, client, auth, f, log); err != nil {
		return partsUpload{}, err
	}
	if auth.Parts == nil {
		return partsUpload{}, output.New("PLATFORM_UNAVAILABLE", "The platform answered a form where parts were asked for.",
			"Update the CLI with whisk update, then run the same whisk uploads add again.", map[string]any{"upload": auth.ID})
	}
	_, _ = io.WriteString(log, scanNoteLine(f, auth.ScanMaxBytes))
	writePartsState(statePath, partsState{ID: auth.ID, UploadID: auth.Parts.UploadID, Org: org, App: app, File: f.path, Bytes: f.size, Modified: modified})
	say("%s (%s, %s) in %d parts", f.name, f.contentType, sizeMB(f.size), auth.Parts.Count)
	return partsUpload{id: auth.ID, parts: *auth.Parts}, nil
}

func startedPartsUpload(s *session, client *api.Client, org, app string, f uploadFile, visibility string, log io.Writer, say func(string, ...any), statePath string, modified time.Time) (partsUpload, error) {
	st, found := readPartsState(statePath)
	resumed, perr := resumeAttempt(s.ctx, client, org, app, st, found)
	choice := resumeDecision(found, perr)
	switch choice {
	case carryOn:
		_, _ = io.WriteString(log, scanNoteLine(f, 0))
		say("carrying on %s: %d of %d parts already stored", f.name, storedParts(resumed), resumed.Count)
		return partsUpload{id: st.ID, parts: resumed}, nil
	case startAgain:
		_ = os.Remove(statePath)
		say("starting %s again: its earlier upload is no longer kept", f.name)
	case giveUp:
		return partsUpload{}, wrap(perr)
	case startFresh:
	}
	return freshPartsUpload(s, client, org, app, f, visibility, log, say, statePath, modified)
}

func sentRemaining(s *session, client *api.Client, org, app string, f uploadFile, up partsUpload, quiet bool) error {
	if !up.parts.Complete {
		refresh := func(ctx context.Context) (api.UploadParts, error) {
			return client.UploadPartsOf(ctx, org, app, up.id, up.parts.UploadID)
		}
		if err := sendParts(s.ctx, client, f.file, up.parts, refresh, uploadProgress(s.env.Stderr, f.size, quiet)); err != nil {
			return stoppedPartWay(err, f, up.id)
		}
	}
	return nil
}

func stoppedPartWay(err error, f uploadFile, id string) error {
	var ae *api.Error
	if errors.As(err, &ae) {
		return wrap(err)
	}
	return partsStopped(err, f.name, f.path, id)
}

func addInParts(s *session, client *api.Client, org, app string, f uploadFile, visibility string, log io.Writer) (api.Upload, error) {
	info, err := f.file.Stat()
	if err != nil {
		return api.Upload{}, output.New("INVALID_REQUEST", "Cannot read "+f.path+": "+err.Error()+".", "Pass the path of a file on this computer.", nil)
	}
	statePath := partsStatePath(s.cfgDir, org, app, f.path, f.size, info.ModTime())
	quiet := s.quiet || s.json
	say := func(format string, a ...any) {
		if !quiet {
			fmt.Fprintf(s.env.Stderr, "upload: "+format+"\n", a...)
		}
	}
	up, err := startedPartsUpload(s, client, org, app, f, visibility, log, say, statePath, info.ModTime())
	if err != nil {
		return api.Upload{}, err
	}
	if err := sentRemaining(s, client, org, app, f, up, quiet); err != nil {
		return api.Upload{}, err
	}
	u, err := api.Send(s.ctx, client, endpoints.CompleteUpload, apitypes.UploadPartsRequest{UploadID: up.parts.UploadID}, org, app, up.id)
	if err != nil {
		return api.Upload{}, wrap(err)
	}
	_ = os.Remove(statePath)
	return u, nil
}

func drained(failures chan error) error {
	select {
	case err := <-failures:
		return err
	default:
		return nil
	}
}

func sendParts(parent context.Context, client *api.Client, file io.ReaderAt, parts api.UploadParts, refresh func(context.Context) (api.UploadParts, error), progress func(int64)) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var mu sync.Mutex
	var current atomic.Pointer[api.UploadParts]
	var sent atomic.Int64
	current.Store(&parts)
	todo, already := partsToSend(parts.Parts)
	sent.Store(already)
	resumed := progress != nil && already > 0
	if resumed {
		progress(already)
	}
	urlFor := func(number int, force bool) (api.UploadPart, error) {
		mu.Lock()
		defer mu.Unlock()
		stale := urlsStale(current.Load().URLsExpireAt, time.Now(), force)
		if stale {
			fresh, err := refresh(ctx)
			if err != nil {
				return api.UploadPart{}, err
			}
			current.Store(&fresh)
		}
		return partOrError(current.Load().Parts, number)
	}
	stored := func(bytes int64) {
		mu.Lock()
		defer mu.Unlock()
		total := sent.Add(bytes)
		if progress != nil {
			progress(total)
		}
	}
	send := func(number int) error {
		return sendPart(ctx, client, file, parts, number, urlFor, stored, 0, false)
	}
	failures := make(chan error, 1)
	err := run.Each(ctx, partWorkers, todo, func(ctx context.Context, number int) error {
		cancelled := ctx.Err() != nil
		if cancelled {
			return nil
		}
		err := send(number)
		if err != nil {
			once(failures, err, cancel)
		}
		return err
	})
	return firstFailure(drained(failures), err)
}

func once(failures chan error, err error, cancel context.CancelFunc) {
	select {
	case failures <- err:
		cancel()
	default:
	}
}

func sendPart(ctx context.Context, client *api.Client, file io.ReaderAt, parts api.UploadParts, number int, urlFor func(int, bool) (api.UploadPart, error), stored func(int64), attempt int, force bool) error {
	p, err := urlFor(number, force)
	if err != nil {
		return err
	}
	skip := p.URL == ""
	if skip {
		return nil
	}
	_, err = client.PutPart(ctx, p.URL, io.NewSectionReader(file, int64(number-1)*parts.PartSize, p.Bytes), p.Bytes)
	if err == nil {
		stored(p.Bytes)
		return nil
	}
	plan := partRetryPlan(partStatusOf(err), attempt, partRetry, ctx.Err() != nil)
	if !plan.Retry {
		return fmt.Errorf("part %d of %d: %w", number, parts.Count, err)
	}
	if werr := uploadPause(ctx, plan.Wait); werr != nil {
		return werr
	}
	return sendPart(ctx, client, file, parts, number, urlFor, stored, attempt+1, plan.Refresh)
}
