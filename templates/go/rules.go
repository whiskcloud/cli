package main

import (
	"cmp"
	"fmt"
	"html"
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
	return fmt.Sprintf("Signed in as %s.", cmp.Or(id.Name, id.Email))
}

func homePage(appName string, id Identity) string {
	return fmt.Sprintf(`<!doctype html><title>%[1]s</title><script defer src="/.whisk/analytics.js"></script><main style="font-family:system-ui;max-width:40rem;margin:4rem auto">
<h1>%[1]s</h1><p>%[2]s</p>
<p><a href="/notes">Notes</a> · <a href="/.whisk/login?return=/">Sign in</a> · <a href="/.whisk/logout?return=/">Sign out</a></p></main>`, html.EscapeString(appName), html.EscapeString(greeting(id)))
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

func deleteRefusal(who Identity, note Note, found bool) *refusal {
	switch {
	case !found || !who.CanSee(note.AuthorID):
		return &refusal{404, "no such note"}
	case !who.CanChange(note.AuthorID):
		return &refusal{403, "only its author or an owner or admin can delete it"}
	}
	return nil
}

func queuesEvents(queueURL, environment string) bool {
	return queueURL != "" && !strings.HasPrefix(environment, "preview:")
}

func wordCount(note Note, found bool) int {
	if !found {
		return -1
	}
	return len(strings.Fields(note.Body))
}

func shutdownWait(grace string) time.Duration {
	seconds, _ := strconv.Atoi(grace)
	return time.Duration(seconds-2) * time.Second
}
