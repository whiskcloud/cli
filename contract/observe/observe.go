package observe

import (
	"path"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

const ErrorsPattern = `SENTRY_DSN|(Sentry|sentry_sdk|sentry)\.(init|Init)\(`

const TracesPattern = `OTEL_EXPORTER_OTLP_(TRACES_)?ENDPOINT|NodeSDK|TracerProvider|registerOTel|opentelemetry-instrument|@opentelemetry/auto-instrumentations-node/register`

var codeExts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".py", ".go"}

var startFiles = []string{"Dockerfile", "Procfile", "package.json"}

var skipDirs = []string{"node_modules", ".venv", "venv", "vendor", "dist", "build", ".next", "__pycache__", ".whisk", ".git", "site-packages", "test", "tests", "__tests__", "spec", "fuzz"}

func Read(p string) bool {
	for _, seg := range strings.Split(path.Dir(p), "/") {
		for _, d := range skipDirs {
			if seg == d {
				return false
			}
		}
	}
	base := path.Base(p)
	for _, f := range startFiles {
		if base == f {
			return true
		}
	}
	if strings.HasSuffix(base, ".Dockerfile") {
		return true
	}
	if strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "test_") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return false
	}
	ext := strings.ToLower(path.Ext(base))
	for _, e := range codeExts {
		if ext == e {
			return true
		}
	}
	return false
}

func Pathspecs() []string {
	return slices.Concat(
		over.Map(codeExts, func(e string) string { return "*" + e }),
		over.Flat(startFiles, func(f string) []string { return []string{f, "*/" + f} }),
		[]string{"*.Dockerfile"},
		over.Map(skipDirs, func(d string) string { return ":(exclude,glob)**/" + d + "/**" }),
		[]string{":(exclude)*_test.go", ":(exclude)*.test.*", ":(exclude)*.spec.*", ":(exclude,glob)**/test_*"},
	)
}
