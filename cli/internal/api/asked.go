package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/endpoints"
)

func sent(path string, in any, none bool, query string, queried bool) (string, any) {
	switch {
	case none:
		return path, nil
	case queried:
		return path + query, nil
	}
	return path, in
}

func askedError(p *PersonRequest) error {
	if p == nil {
		return nil
	}
	return &Error{
		Status:  202,
		Code:    "NEEDS_HUMAN",
		Message: "A person approves this before it happens: " + strings.Join(p.Summary, "; ") + ".",
		Fix: fmt.Sprintf("Show the person this link and ask them to approve it, signed in: %s. It waits 24 hours. Then run whisk requests show %s --wait to wait for them.",
			p.URL, p.ID),
		Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
		Details: map[string]any{"url": p.URL, "request_id": p.ID, "summary": p.Summary, "expires_at": p.ExpiresAt},
	}
}

func answerInto[Out any](out *Out) any {
	if _, none := any(*out).(endpoints.None); none {
		return nil
	}
	return out
}

func runsPath(org, app string, f RunFilter) string {
	return runsQueried(appPath(org, app)+"/runs", queryValues(map[string]string{"function": f.Function, "status": f.Status, "since": stamp(f.Since)}).Encode())
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func runsQueried(path, query string) string {
	if query == "" {
		return path
	}
	return path + "?" + query
}

func (q LogQuery) values() url.Values {
	return queryValues(map[string]string{"env": q.Env, "q": q.Grep, "since": q.Since, "limit": positive(q.Limit)})
}

func tailPath(org, app string, q LogQuery, since string) string {
	following := queryValues(map[string]string{"env": q.Env, "q": q.Grep, "since": lo.CoalesceOrEmpty(since, q.Since), "limit": positive(q.Limit), "stream": "true"})
	return appPath(org, app) + "/logs?" + following.Encode()
}

func keptFrom(method, path string, status int, asked PersonRequest, err error) (*PersonRequest, error) {
	if err != nil || asked.ID == "" {
		return nil, &Error{Status: status, Code: "PLATFORM_UNAVAILABLE", Message: method + " " + path + " answered 202 without the request it kept.", Fix: "Retry with backoff."}
	}
	return &asked, nil
}

func isKept(status int) bool { return status == http.StatusAccepted }
