package stub

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	werrors "github.com/whisk-run/contract/errors"
)

type api struct {
	stub           *stub
	inngest        *httputil.ReverseProxy
	sendingDomains *emailDomains
}

func newAPI(s *stub) *api {
	a := &api{stub: s, sendingDomains: newEmailDomains()}
	if s.inngestURL != nil {
		a.inngest = httputil.NewSingleHostReverseProxy(s.inngestURL)
		director := a.inngest.Director
		// nosemgrep: go.lang.security.reverseproxy-director.reverseproxy-director
		a.inngest.Director = func(r *http.Request) {
			director(r)
			r.Host = s.inngestURL.Host
		}
	}
	return a
}

func (a *api) bearerOK(r *http.Request) bool {
	return bearerMatches(r.Header.Get("Authorization"), a.stub.serviceToken)
}

func bearerMatches(header, token string) bool {
	return strings.TrimPrefix(header, "Bearer ") == token && header != ""
}

type enqueueRequest struct {
	Name      string          `json:"name"`
	Data      json.RawMessage `json:"data"`
	DedupeKey string          `json:"dedupe_key,omitempty"`
}

const eventTimeout = 30 * time.Second

const (
	approvalRequested = "whisk/approval.requested"
	approvalDecided   = "whisk/approval.decided"
)

func authRequired(message, fix string) werrors.Body {
	return werrors.New("AUTH_REQUIRED", message, fix, nil)
}

func noEngineRouteBody(method, path string) werrors.Body {
	return werrors.New("NOT_FOUND", fmt.Sprintf("The stub does not serve %s %s and no workflow engine is configured.", method, path), "See GET /v1/stub for the endpoints this stub serves. Start without --no-inngest to serve the workflow API here.", nil)
}

func sendsEvents(method, path string) bool {
	return method == http.MethodPost && strings.HasPrefix(path, "/e/")
}
