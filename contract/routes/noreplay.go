package routes

import (
	"slices"
	"strings"
)

var noReplay = []string{
	"/device/code",
	"/device/token",
	"/tokens/git",

	"/orgs/{org}/tokens",
	"/orgs/{org}/apps/{app}/deploy-keys",
	"/orgs/{org}/apps/{app}/db/url",
	"/orgs/{org}/apps/{app}/db/query",
	"/orgs/{org}/apps/{app}/db/schema",
	"/orgs/{org}/apps/{app}/db/imports",
	"/orgs/{org}/apps/{app}/uploads",
	"/orgs/{org}/apps/{app}/uploads/links",
	"/orgs/{org}/members",
	"/orgs/{org}/members/{id}/invite",
	"/orgs/{org}/apps/{app}/customers",
	"/orgs/{org}/apps/{app}/demo",
	"/orgs/{org}/apps/{app}/demo/people",
	"/orgs/{org}/github/installations",
	"/orgs/{org}/billing/portal",
	"/orgs/{org}/billing/pay/{id}/start",
	"/orgs/{org}/billing/pay/{id}/finish",
	"/orgs/{org}/billing/invoices/{invoice}/pay",

	"/app-demos/{code}/copies",
}

func NoReplayRoutes() []string { return slices.Clone(noReplay) }

func NoReplay(path string) bool {
	bare := beforeQuery(path)
	return slices.ContainsFunc(noReplay, func(p string) bool { return MatchRoute(p, bare) })
}

func MatchRoute(pattern, path string) bool { return patternMatches(pattern, path) }

func patternMatches(pattern, path string) bool {
	ps, xs := strings.Split(pattern, "/"), strings.Split(path, "/")
	if len(ps) != len(xs) {
		return false
	}
	for i, s := range ps {
		wild := strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")
		if (wild && xs[i] == "") || (!wild && s != xs[i]) {
			return false
		}
	}
	return true
}
