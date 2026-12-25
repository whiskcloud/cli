package doctor

import (
	"github.com/whisk-run/contract/custom"
	"github.com/whisk-run/contract/redirects"
)

type parsedRepo struct {
	dockerfile       []instruction
	start            []startCommand
	goFiles          map[string]goFacts
	graphs           []graphRead
	keyOwners        map[string][]string
	changes          []custom.Change
	changeProblems   map[string][]custom.Problem
	moved            []custom.Moved
	movedProblems    map[string][]custom.Problem
	redirects        redirectRead
	manifestProblems []problem
	remote           string
	oldLinks         map[string][]oldLink
	sentOn           map[oldAddressed]bool
}

type redirectRead struct {
	set      RedirectSet
	out      outcome
	problems []redirects.Problem
	chains   []Finding
}

type secretScan struct {
	hits []secretHit
	err  error
}

func manifestValid(r Repo) bool { return r.HasManifest && r.ManifestErr == nil }

func chainable(set RedirectSet, out outcome, problems []redirects.Problem) RedirectSet {
	clean := len(out.findings) == 0 && len(problems) == 0
	if !clean {
		return RedirectSet{}
	}
	return set
}

func readKeyOwners(r Repo) map[string][]string {
	unread := !manifestValid(r)
	if unread {
		return nil
	}
	return connectionKeyOwners(r.Manifest)
}
