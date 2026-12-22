//purity:shell

package whisk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	if refused := resumeRefusal(choice, perr); refused != nil {
		return partsUpload{}, wrap(refused)
	}
	switch choice {
	case carryOn:
		return carriedOnUpload(f, st.ID, resumed, log, say), nil
	case startAgain:
		forgetUpload(statePath, f.name, say)
	case startFresh, giveUp:
	}
	return freshPartsUpload(s, client, org, app, f, visibility, log, say, statePath, modified)
}

func carriedOnUpload(f uploadFile, id string, resumed api.UploadParts, log io.Writer, say func(string, ...any)) partsUpload {
	_, _ = io.WriteString(log, scanNoteLine(f, 0))
	say("carrying on %s: %d of %d parts already stored", f.name, storedParts(resumed), resumed.Count)
	return partsUpload{id: id, parts: resumed}
}

func forgetUpload(statePath, name string, say func(string, ...any)) {
	_ = os.Remove(statePath)
	say("starting %s again: its earlier upload is no longer kept", name)
}

type partSender struct {
	ctx      context.Context
	mu       sync.Mutex
	current  atomic.Pointer[api.UploadParts]
	sent     atomic.Int64
	refresh  func(context.Context) (api.UploadParts, error)
	progress func(int64)
}

func (w *partSender) urlFor(number int, force bool) (api.UploadPart, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	stale := urlsStale(w.current.Load().URLsExpireAt, time.Now(), force)
	if stale {
		fresh, err := w.refresh(w.ctx)
		if err != nil {
			return api.UploadPart{}, err
		}
		w.current.Store(&fresh)
	}
	return partOrError(w.current.Load().Parts, number)
}

func (w *partSender) stored(bytes int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	total := w.sent.Add(bytes)
	if w.progress != nil {
		w.progress(total)
	}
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
	w := &partSender{ctx: ctx, refresh: refresh, progress: progress}
	w.current.Store(&parts)
	todo, already := partsToSend(parts.Parts)
	w.sent.Store(already)
	resumed := reportsResumed(progress != nil, already)
	if resumed {
		progress(already)
	}
	send := func(number int) error {
		return sendPart(ctx, client, file, parts, number, w.urlFor, w.stored, 0, false)
	}
	failures := make(chan error, 1)
	err := run.Each(ctx, partWorkers, todo, func(ctx context.Context, number int) error {
		if ctx.Err() != nil {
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
	skip := alreadyStored(p)
	if skip {
		return nil
	}
	_, unsent := client.PutPart(ctx, p.URL, io.NewSectionReader(file, partOffset(number, parts.PartSize), p.Bytes), p.Bytes)
	if unsent == nil {
		stored(p.Bytes)
		return nil
	}
	return retryPart(ctx, client, file, parts, number, urlFor, stored, attempt, unsent)
}

func retryPart(ctx context.Context, client *api.Client, file io.ReaderAt, parts api.UploadParts, number int, urlFor func(int, bool) (api.UploadPart, error), stored func(int64), attempt int, unsent error) error {
	plan := partRetryPlan(partStatusOf(unsent), attempt, partRetry, ctx.Err() != nil)
	if !plan.Retry {
		return fmt.Errorf("part %d of %d: %w", number, parts.Count, unsent)
	}
	if werr := uploadPause(ctx, plan.Wait); werr != nil {
		return werr
	}
	return sendPart(ctx, client, file, parts, number, urlFor, stored, attempt+1, plan.Refresh)
}

func readPartsState(path string) (partsState, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return partsState{}, false
	}
	var st partsState
	if err := json.Unmarshal(b, &st); err != nil {
		return partsState{}, false
	}
	return usableState(st)
}

func writePartsState(path string, st partsState) {
	b, _ := json.Marshal(st)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(path, b, 0o600)
}
