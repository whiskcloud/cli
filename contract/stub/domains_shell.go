//purity:shell

package stub

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

func (a *api) domains(w http.ResponseWriter, r *http.Request, rest string) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("The domain routes need the app's service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	action, id := domainAction(r.Method, rest)
	map[string]func(http.ResponseWriter, *http.Request, string){
		"list":    a.listDomains,
		"add":     a.addDomain,
		"verify":  a.verifyDomain,
		"remove":  a.removeDomain,
		"unknown": a.unknownDomainRoute,
	}[action](w, r, id)
}

func (a *api) listDomains(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, 200, apitypes.List[apitypes.Domain]{Items: a.stub.store.domains.list()})
}

func (a *api) addDomain(w http.ResponseWriter, r *http.Request, _ string) {
	var in apitypes.DomainRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<14))
	if err := dec.Decode(&in); err != nil {
		writeError(w, r, 400, werrors.New("INVALID_REQUEST", "The body is not JSON.", `Send {"hostname": "results.lab.example"}.`, nil))
		return
	}
	host, problem := domainHost(in.Hostname)
	if problem != nil {
		writeError(w, r, 400, *problem)
		return
	}
	dom, added := a.stub.store.domains.add(host, domainTargetOf(a.stub.manifest.Name), newULID(), "whisk-verify-"+strings.ToLower(randomToken(9)), time.Now().UTC())
	if !added {
		writeError(w, r, 409, werrors.New("DOMAIN_TAKEN", "That hostname is already registered on Whisk.", "Use a hostname you control that is not already added.", map[string]any{"hostname": host}))
		return
	}
	a.stub.logf("custom domain %s added (%s); names under .test or .example verify at once here", host, dom.ID)
	writeJSON(w, 201, dom)
}

func (a *api) verifyDomain(w http.ResponseWriter, r *http.Request, id string) {
	dom, found := a.stub.store.domains.verify(id)
	if !found {
		writeError(w, r, 404, werrors.New("NOT_FOUND", "That domain was not found.", "List the app's domains with GET .../domains.", nil))
		return
	}
	if !dom.Verified {
		writeError(w, r, 409, unverifiedDomain(dom))
		return
	}
	writeJSON(w, 200, dom)
}

func (a *api) removeDomain(w http.ResponseWriter, r *http.Request, id string) {
	removed := a.stub.store.domains.remove(id)
	if !removed {
		writeError(w, r, 404, werrors.New("NOT_FOUND", "That domain was not found.", "List the app's domains with GET .../domains.", nil))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) unknownDomainRoute(w http.ResponseWriter, r *http.Request, _ string) {
	writeError(w, r, 405, werrors.New("INVALID_REQUEST", r.Method+" is not a domain route.", "GET or POST .../domains, POST .../domains/{id}/verify, DELETE .../domains/{id}.", nil))
}

func (d *domains) list() []apitypes.Domain {
	d.mu.Lock()
	defer d.mu.Unlock()
	return domainsByHostname(d.items)
}

func (d *domains) add(host, target, id, token string, at time.Time) (apitypes.Domain, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	taken := domainTaken(d.items, host)
	made := pendingDomain(id, host, target, token, at)
	d.items = keptDomain(d.items, made, taken)
	return made, !taken
}

func (d *domains) verify(id string) (apitypes.Domain, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	current, found := domainByID(d.items, id)
	next := verifiedDomain(current)
	d.items = replacedDomain(d.items, next, found)
	return next, found
}

func (d *domains) remove(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	kept, removed := withoutDomain(d.items, id)
	d.items = kept
	return removed
}
