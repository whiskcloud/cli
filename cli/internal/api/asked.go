package api

import (
	"fmt"
	"strings"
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
