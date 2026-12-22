package doctor

import (
	"path"
	"regexp"
	"strings"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/observe"
)

var (
	errorsStarted = regexp.MustCompile(observe.ErrorsPattern)
	tracesStarted = regexp.MustCompile(observe.TracesPattern)
	staticServers = regexp.MustCompile(`^(?:docker\.io/)?(?:library/)?(?:nginx|nginxinc/[^:@]+|caddy|httpd|joseluisq/static-web-server|lipanski/docker-static-website|pierrezemb/gostatic)(?:[:@]|$)`)
)

func w140(r Repo, _ Context) outcome {
	return observeRule(r, "W140", errorsStarted, "Nothing in the app starts a Sentry SDK, so only the stacks it prints reach the Errors page, without the request or what the framework catches quietly.")
}

func w141(r Repo, _ Context) outcome {
	return observeRule(r, "W141", tracesStarted, "Nothing in the app starts an OpenTelemetry SDK, so its requests never reach the Traces page or whisk traces.")
}

func observeRule(r Repo, id string, marks *regexp.Regexp, message string) outcome {
	if why := observeSkip(r); why != "" {
		return skip(id, why)
	}
	for _, f := range r.Files {
		if text := observedText(f); text != nil && marks.Match(text) {
			return outcome{}
		}
	}
	file, line := observeAt(r)
	return one(id, file, line, message)
}

func observeAt(r Repo) (string, int) {
	for _, c := range r.parsed.start {
		if c.File != "" && c.Line > 0 {
			return c.File, c.Line
		}
	}
	if r.HasManifest {
		return manifestFile, 0
	}
	return "", 0
}

func observeSkip(r Repo) string {
	if len(r.Stack.Langs) == 0 {
		return "no TypeScript, JavaScript, Python or Go app here"
	}
	if names := dockerfiles(r); len(names) > 0 {
		if image := finalImage(instructions(r)); staticServers.MatchString(image) {
			return "the image " + image + " only serves files"
		}
	}
	return ""
}

func observedText(f File) []byte {
	if f.Content == nil || stack.IsTest(f.Path) || stack.IsVendored(f.Path) {
		return nil
	}
	if lang := stack.LangOf(f.Path); lang != "" {
		return stripComments(lang, f.Content)
	}
	switch base := path.Base(f.Path); {
	case base == "Dockerfile", strings.HasSuffix(base, ".Dockerfile"), base == "Procfile", base == "package.json":
		return f.Content
	}
	return nil
}
