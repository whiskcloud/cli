package whisk

import (
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"

	"github.com/whisk-run/cli/internal/api"
)

func TestDataLines(t *testing.T) {
	point := time.Date(2026, 9, 8, 9, 0, 0, 0, time.UTC)
	kept := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		r    *api.DataRollback
		want []string
	}{
		{"none", nil, nil},
		{"waiting", &api.DataRollback{State: apitypes.DataRollbackWaiting, FromDeploy: "d1", PointAt: point},
			[]string{"data: going back to " + at(time.Local, point) + ", just before deploy d1's migration"}},
		{"held", &api.DataRollback{State: apitypes.DataRollbackHeld, FromDeploy: "d1", PointAt: point},
			[]string{"data: going back to " + at(time.Local, point) + ", just before deploy d1's migration; the app's requests wait meanwhile"}},
		{"restored from the instant copy, kept until a time", &api.DataRollback{State: apitypes.DataRollbackRestored, FromDeploy: "d1", PointAt: point, Instant: true, Aside: "app_x_pre_1", KeptUntil: &kept},
			[]string{"data: as it was at " + at(time.Local, point) + ", just before deploy d1's migration, from the instant copy taken then",
				"  the database it replaced is kept as app_x_pre_1 until " + when(time.Local, &kept) + ": whisk db query --database app_x_pre_1 reads it"}},
		{"given back", &api.DataRollback{State: apitypes.DataRollbackGivenBack, FromDeploy: "d1", PointAt: point},
			[]string{"data: given back, as the rollback did not go live: the database is the one that was live"}},
		{"unchanged", &api.DataRollback{State: apitypes.DataRollbackUnchanged, FromDeploy: "d1", PointAt: point},
			[]string{"data: unchanged, as the rollback ended before it put anything back"}},
	}
	for _, c := range cases {
		if got := dataLines(time.Local, c.r); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s: dataLines = %q, want %q", c.name, got, c.want)
		}
	}
}
