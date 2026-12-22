package main

import (
	"cmp"
	"fmt"
	"html"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func command(args []string) string {
	if len(args) > 1 {
		return args[1]
	}
	return ""
}

func greeting(id Identity) string {
	if id.Audience == "anonymous" {
		return "You are not signed in."
	}
	return fmt.Sprintf("Signed in as %s (%s, roles: %s).", cmp.Or(id.Name, id.Email), id.Audience, orNone(strings.Join(id.Roles, ", ")))
}

func orNone(s string) string {
	return cmp.Or(s, "none")
}

func homePage(appName string, id Identity) string {
	return fmt.Sprintf(`<!doctype html><title>%[1]s</title><main style="font-family:system-ui;max-width:40rem;margin:4rem auto">
<h1>%[1]s</h1><p>%[2]s</p>
<p><a href="/me">/me</a> · <a href="/notes">/notes</a> · <a href="/.whisk/login?return=/">sign in</a> · <a href="/.whisk/logout?return=/">sign out</a></p></main>`, html.EscapeString(appName), html.EscapeString(greeting(id)))
}

type refusal struct {
	status  int
	message string
}

func posterRefusal(id Identity) *refusal {
	if id.UserID == "" {
		return &refusal{403, "a signed-in person is required"}
	}
	return nil
}

func textRefusal(text string) *refusal {
	if text == "" {
		return &refusal{400, "body is required"}
	}
	return nil
}

func adminRefusal(who Identity) *refusal {
	if !who.HasRole("owner", "admin") {
		return &refusal{403, "owner or admin role required"}
	}
	return nil
}

func cookieNames(cookies []*http.Cookie) []string {
	sorted := slices.Sorted(func(yield func(string) bool) {
		for _, c := range cookies {
			if !yield(c.Name) {
				return
			}
		}
	})
	return slices.AppendSeq([]string{}, slices.Values(sorted))
}

func orEmpty[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func merged(base, over map[string]any) map[string]any {
	return maps.Collect(func(yield func(string, any) bool) {
		for _, part := range []map[string]any{base, over} {
			for _, name := range slices.Sorted(maps.Keys(part)) {
				if !yield(name, part[name]) {
					return
				}
			}
		}
	})
}

func sumNumbers(values any) float64 {
	numbers, _ := values.([]any)
	sum := 0.0
	for _, n := range numbers {
		if f, ok := n.(float64); ok {
			sum += f
		}
	}
	return sum
}

func stoppedCleanly(stopped, err error) error {
	if stopped != nil {
		return nil
	}
	return err
}

func shutdownWait(grace string) time.Duration {
	seconds, _ := strconv.Atoi(grace)
	return time.Duration(seconds-2) * time.Second
}
