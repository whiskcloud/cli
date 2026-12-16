package whisk

import (
	"testing"

	"github.com/whisk-run/cli/internal/api"
)

func TestRestartDeploy(t *testing.T) {
	for _, c := range []struct {
		name   string
		recent []api.Deploy
		want   string
		ok     bool
	}{
		{"the newest is production's", []api.Deploy{{ID: "d3", Environment: "production"}, {ID: "d2", Environment: "production"}}, "d3", true},
		{"a preview's deploy came in between", []api.Deploy{{ID: "d4", Environment: "preview:new-form"}, {ID: "d3", Environment: "production"}}, "d3", true},
		{"no deploys", nil, "", false},
	} {
		d, ok := restartDeploy(c.recent)
		if d.ID != c.want || ok != c.ok {
			t.Errorf("%s: %q %v, want %q %v", c.name, d.ID, ok, c.want, c.ok)
		}
	}
}
