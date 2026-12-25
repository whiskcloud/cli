//purity:shell

package scaffold

import (
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/cli/internal/hostfiles"
	"github.com/whisk-run/cli/internal/stack"
	"gopkg.in/yaml.v3"
)

func Manifest(slug string, s stack.Stack, h hostfiles.Found) string {
	return strings.Join(slices.Concat(
		[]string{
			"# whisk.yaml, conventions version 1. `whisk schema` documents every field;",
			"# `whisk doctor` checks this file and the code against the conventions.",
		},
		origin(h),
		routesAndHealth(ManifestName(slug), h),
		migrateLines(s, h),
		buildLines(h),
		secretLines(h),
		envLines(h),
		storeAndWorkers(h),
		trailingExamples,
	), "\n") + "\n"
}

func ManifestName(slug string) string {
	var v any
	if err := yaml.Unmarshal([]byte(slug), &v); err == nil && v == slug {
		return slug
	}
	return strconv.Quote(slug)
}
