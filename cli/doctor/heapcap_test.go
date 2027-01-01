package doctor

import (
	"testing"

	"github.com/whisk-run/cli/internal/api"
)

func TestHeapCapFarBelowTheAppsMemory(t *testing.T) {
	yaml := func(extra string) map[string]string {
		return map[string]string{"whisk.yaml": passing["whisk.yaml"] + extra}
	}
	docker := func(line string) map[string]string {
		return map[string]string{"Dockerfile": passing["Dockerfile"] + "\n" + line + "\n"}
	}
	for _, c := range []struct {
		name      string
		files     map[string]string
		memoryMiB int64
		found     int
		skipped   bool
	}{
		{"set for a small plan, then given 2 GiB", yaml("# NODE_OPTIONS: --max-old-space-size=1\n  OPTS: \"--max-old-space-size=224\"\n"), 2048, 1, false},
		{"fits the plan it was set for", yaml("  OPTS: \"--max-old-space-size=224\"\n"), 512, 0, false},
		{"in the Dockerfile", docker("ENV NODE_OPTIONS=--max_old_space_size=256"), 2048, 1, false},
		{"as an argument of the command", docker(`CMD ["node", "--max-old-space-size", "256", "a.js"]`), 2048, 1, false},
		{"a comment", docker("# --max-old-space-size=100"), 2048, 0, false},
		{"no cap", nil, 2048, 0, false},
		{"no cap and no answer", nil, 0, 0, false},
		{"memory unknown", docker("ENV NODE_OPTIONS=--max-old-space-size=256"), 0, 0, true},
	} {
		got := w183(repoOf(with(passing, c.files)), Context{Validation: &api.Validation{MemoryBytes: c.memoryMiB << 20}})
		if len(got.findings) != c.found || (len(got.skipped) > 0) != c.skipped {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
