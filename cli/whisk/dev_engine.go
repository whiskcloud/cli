package whisk

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

const engineDownload = 10 * time.Minute

func engineName(goos string) string { return engineFile("engine", goos) }

func engineFile(name, goos string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

type devEngineKind struct {
	route, dir, file, what, needs string
}

var (
	commerceKind = devEngineKind{route: "commerce-engine", dir: "engine", file: "engine", what: "commerce engine", needs: "A shop runs on Whisk's commerce engine"}
	contentKind  = devEngineKind{route: "content-engine", dir: "content-engine", file: "content", what: "content engine", needs: "A site's editor runs on Whisk's content engine"}
)

type engineStep int

const (
	engineFetch engineStep = iota
	engineUseKept
	engineNeedAuth
	engineOffline
	engineFailed
	engineInstall
)

func engineStart(have string, signedIn bool) engineStep {
	switch {
	case signedIn:
		return engineFetch
	case have != "":
		return engineUseKept
	}
	return engineNeedAuth
}

func engineAfter(have string, err error, current bool) engineStep {
	var down *api.Unavailable
	switch {
	case err != nil && have != "" && errors.As(err, &down):
		return engineOffline
	case err != nil:
		return engineFailed
	case current:
		return engineUseKept
	}
	return engineInstall
}

func engineAuthRequired(needs string) *output.Error {
	return output.New("AUTH_REQUIRED", needs+", which whisk dev downloads for people signed in to Whisk.",
		"Run whisk login (or set WHISK_TOKEN), then run whisk dev again.", nil)
}

func engineFailure(what, why string) *output.Error {
	return output.New("PLATFORM_UNAVAILABLE", "Whisk's "+what+" could not be downloaded: "+why, "Run whisk dev again; if it fails the same way, report it with whisk feedback --kind bug.", nil)
}

func digestUnnamed(what, named string) error {
	if named != "" {
		return nil
	}
	return engineFailure(what, "the platform named no digest for it.")
}

func engineMismatch(what, computed, named string) error {
	if computed == named {
		return nil
	}
	return engineFailure(what, "what arrived is not what the platform named.")
}

func matchingDigest(computed, recorded string) string {
	if computed == strings.TrimSpace(recorded) {
		return computed
	}
	return ""
}

func engineLocation(cfgDir string, k devEngineKind, goos string) (string, string) {
	dir := filepath.Join(cfgDir, k.dir)
	return dir, filepath.Join(dir, engineFile(k.file, goos))
}

func keptNotes(step engineStep, what string) []string {
	if step != engineOffline {
		return nil
	}
	return []string{"the platform could not be reached; running the " + what + " kept from before"}
}
