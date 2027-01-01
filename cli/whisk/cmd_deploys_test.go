package whisk

import (
	"slices"
	"strings"
	"testing"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/status"
)

func TestDeploysInAStatus(t *testing.T) {
	all := []api.Deploy{{ID: "d", Status: status.DeployFailed}, {ID: "c", Status: status.DeployLive}, {ID: "b", Status: status.DeployFailed}, {ID: "a", Status: status.DeployFailed}}
	for _, c := range []struct {
		wanted string
		limit  int
		asked  int
		ids    []string
		none   string
	}{
		{"", 20, 20, []string{"d", "c", "b", "a"}, "No deploys yet"},
		{"all", 20, 20, []string{"d", "c", "b", "a"}, "No deploys yet"},
		{"failed", 2, 200, []string{"d", "b"}, "newest 200 deploys is failed"},
		{"blocked", 20, 200, []string{}, "newest 200 deploys is blocked"},
	} {
		got := lo.Map(deploysIn(all, c.wanted, c.limit), func(d api.Deploy, _ int) string { return d.ID })
		if !slices.Equal(got, c.ids) || deploysAsked(c.wanted, c.limit) != c.asked || !strings.Contains(noDeploysIn(c.wanted, ""), c.none) || deployStatusError(c.wanted) != nil {
			t.Errorf("--status %q: got %v, asked %d, said %q", c.wanted, got, deploysAsked(c.wanted, c.limit), noDeploysIn(c.wanted, ""))
		}
	}
	if err := deployStatusError("broken"); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("an unknown status: %v", err)
	}
}
