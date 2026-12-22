package contract

import (
	"strings"
	"testing"
)

func TestSkillQuickStartDeploysFirst(t *testing.T) {
	start := strings.Index(Skill, "## Quick start")
	first := strings.Index(Skill, "## 1. What Whisk is")
	if start < 0 || first < 0 || start > first {
		t.Fatalf("SKILL.md must open with ## Quick start before ## 1")
	}
	qs := Skill[start:first]
	steps := []string{"whisk init --template", "whisk deploy", "Build what they asked for", "whisk login"}
	at := 0
	for _, s := range steps {
		i := strings.Index(qs[at:], s)
		if i < 0 {
			t.Fatalf("the quick start must name %q after the steps before it", s)
		}
		at += i
	}
}
