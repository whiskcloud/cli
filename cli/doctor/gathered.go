package doctor

import (
	"slices"

	"github.com/samber/lo"
)

func gathered(parts []outcome) outcome {
	return outcome{
		findings: slices.Concat(lo.Map(parts, func(o outcome, _ int) []Finding { return o.findings })...),
		skipped:  slices.Concat(lo.Map(parts, func(o outcome, _ int) []string { return o.skipped })...),
	}
}
