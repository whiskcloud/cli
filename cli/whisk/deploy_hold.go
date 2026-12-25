package whisk

import (
	"slices"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/apitypes"

	"github.com/whisk-run/cli/internal/api"
)

func unsettled(d api.Deploy) bool {
	return (d.Data != nil && d.Data.EndedAt == nil) || (d.Hold != nil && d.Hold.EndedAt == nil)
}

func settlesOn(d api.Deploy, done bool, now, deadline time.Time) bool {
	return !done && unsettled(d) && now.Before(deadline)
}

func followedFacts(loc *time.Location, d api.Deploy) (map[string]any, []string) {
	facts := lo.Assign(entry("data", d.Data != nil, d.Data), entry("hold", d.Hold != nil, d.Hold))
	return facts, slices.Concat(dataLines(loc, d.Data), holdLines(loc, d.Hold))
}

func holdLines(loc *time.Location, h *apitypes.UpdateHold) []string {
	if h == nil {
		return nil
	}
	switch h.State {
	case apitypes.UpdateHoldHeld:
		return []string{"switch: the app's requests wait while the update switches"}
	case apitypes.UpdateHoldSwitched:
		return []string{"switch: the app's requests waited " + waited(h) + " while the update switched, so nothing was written in between"}
	case apitypes.UpdateHoldPutBack:
		if h.PointAt != nil {
			return heldPutBack(" at " + when(loc, h.PointAt))
		}
		return heldPutBack("")
	case apitypes.UpdateHoldUnchanged:
		return []string{"switch: the update did not go live and changed no data, and the version that was live answers again"}
	case apitypes.UpdateHoldReleased:
		return []string{"switch: the update went on while the version that was live served"}
	}
	return []string{"switch: " + string(h.State)}
}

func heldPutBack(point string) []string {
	return []string{"switch: the update did not go live, so its data was put back as it was" + point + ", and the version that was live answers again"}
}

func waited(h *apitypes.UpdateHold) string {
	if h.EndedAt == nil {
		return "until it ends"
	}
	return spanWords(max(h.EndedAt.Sub(h.StartedAt), time.Second))
}
