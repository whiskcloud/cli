package whisk

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

var (
	partsFrom int64 = 16 << 20
	partRetry       = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
)

const partWorkers = 6

type partsState struct {
	ID       string    `json:"id"`
	UploadID string    `json:"upload_id"`
	Org      string    `json:"org"`
	App      string    `json:"app"`
	File     string    `json:"file"`
	Bytes    int64     `json:"bytes"`
	Modified time.Time `json:"modified"`
}

func partsStatePath(cfgDir, org, app, file string, size int64, modified time.Time) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%d\x00%d", org, app, file, size, modified.UnixNano()))
	return filepath.Join(cfgDir, "uploads", hex.EncodeToString(sum[:16])+".json")
}

func storedParts(p api.UploadParts) int {
	return lo.CountBy(p.Parts, func(pt api.UploadPart) bool { return pt.ETag != "" })
}

func usableState(st partsState) (partsState, bool) {
	if st.ID == "" || st.UploadID == "" {
		return partsState{}, false
	}
	return st, true
}

type retryDecision struct {
	Retry, Refresh bool
	Wait           time.Duration
}

func partRetryPlan(status, attempt int, schedule []time.Duration, ctxDone bool) retryDecision {
	retryable := status == 0 || status == 403 || status == 408 || status == 429 || status >= 500
	if !retryable || attempt >= len(schedule) || ctxDone {
		return retryDecision{}
	}
	return retryDecision{Retry: true, Refresh: status == 403, Wait: schedule[attempt]}
}

func partStatusOf(err error) int {
	var pe *api.PartError
	if errors.As(err, &pe) {
		return pe.Status
	}
	return 0
}

func partsToSend(parts []api.UploadPart) ([]int, int64) {
	todo := lo.FilterMap(parts, func(p api.UploadPart, _ int) (int, bool) { return p.Number, p.ETag == "" })
	sent := lo.SumBy(lo.Filter(parts, func(p api.UploadPart, _ int) bool { return p.ETag != "" }), func(p api.UploadPart) int64 { return p.Bytes })
	return todo, sent
}

func urlsStale(expiresAt, now time.Time, force bool) bool {
	return force || (!expiresAt.IsZero() && expiresAt.Sub(now) < 5*time.Minute)
}

func partOrError(parts []api.UploadPart, number int) (api.UploadPart, error) {
	p, found := lo.Find(parts, func(p api.UploadPart) bool { return p.Number == number })
	if !found {
		return api.UploadPart{}, fmt.Errorf("the platform did not name part %d", number)
	}
	return p, nil
}

type resumeChoice int

const (
	startFresh resumeChoice = iota
	carryOn
	startAgain
	giveUp
)

func resumeDecision(stateFound bool, partsErr error) resumeChoice {
	var ae *api.Error
	switch {
	case !stateFound:
		return startFresh
	case partsErr == nil:
		return carryOn
	case errors.As(partsErr, &ae) && (ae.Code == "UPLOAD_NOT_RESUMABLE" || ae.Code == "NOT_FOUND"):
		return startAgain
	}
	return giveUp
}

func partsStopped(err error, name, path, id string) *output.Error {
	return output.New("PLATFORM_UNAVAILABLE", name+" stopped part way: "+err.Error()+".",
		"Run the same whisk uploads add again; it carries on from the parts already stored.", map[string]any{"file": path, "upload": id})
}

func firstFailure(first, err error) error {
	if first != nil {
		return first
	}
	return err
}

func scanNoteLine(f uploadFile, limit int64) string {
	if note := uploadScanNote(f, limit); note != "" {
		return note + "\n"
	}
	return ""
}

func reportsResumed(reporting bool, already int64) bool {
	return reporting && already > 0
}

func alreadyStored(p api.UploadPart) bool {
	return p.URL == ""
}

func partOffset(number int, size int64) int64 {
	return int64(number-1) * size
}

func resumeRefusal(choice resumeChoice, partsErr error) error {
	if choice != giveUp {
		return nil
	}
	return partsErr
}
