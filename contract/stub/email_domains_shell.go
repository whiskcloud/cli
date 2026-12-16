//purity:shell

package stub

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	werrors "github.com/whisk-run/contract/errors"
)

func (a *api) emailDomains(w http.ResponseWriter, r *http.Request, rest string) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("Sending domains need the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	action, id := emailDomainAction(r.Method, rest)
	map[string]func(http.ResponseWriter, *http.Request, string){
		"list":    a.listEmailDomains,
		"add":     a.addEmailDomain,
		"get":     a.getEmailDomain,
		"verify":  a.verifyEmailDomain,
		"remove":  a.removeEmailDomain,
		"unknown": a.unknownEmailDomainRoute,
	}[action](w, r, id)
}

func (a *api) listEmailDomains(w http.ResponseWriter, _ *http.Request, _ string) {
	writeJSON(w, 200, map[string]any{"items": a.sendingDomains.list()})
}

func (a *api) getEmailDomain(w http.ResponseWriter, r *http.Request, id string) {
	e, found := a.sendingDomains.get(id)
	if !found {
		writeError(w, r, 404, emailDomainNotFound(id))
		return
	}
	writeJSON(w, 200, e)
}

func (a *api) addEmailDomain(w http.ResponseWriter, r *http.Request, _ string) {
	var in struct {
		Domain string `json:"domain"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<10))
	if err := dec.Decode(&in); err != nil {
		writeError(w, r, 400, werrors.New("INVALID_REQUEST", "The request body is not JSON.", "Send {domain}.", nil))
		return
	}
	name, status, problem := emailDomainProblem(in.Domain)
	if problem != nil {
		writeError(w, r, status, *problem)
		return
	}
	e, created := a.sendingDomains.register(name, a.stub.manifest.Name, newULID(), time.Now().UTC())
	if !created {
		writeJSON(w, 200, e)
		return
	}
	a.stub.logf("sending domain %s registered; publish its records, then check it", name)
	writeJSON(w, 201, e)
}

func (a *api) verifyEmailDomain(w http.ResponseWriter, r *http.Request, id string) {
	e, found := a.sendingDomains.check(id, time.Now().UTC())
	if !found {
		writeError(w, r, 404, emailDomainNotFound(id))
		return
	}
	a.stub.logf("sending domain %s verified (locally there is no DNS to wait for)", e.Domain)
	writeJSON(w, 200, e)
}

func (a *api) removeEmailDomain(w http.ResponseWriter, r *http.Request, id string) {
	e, found := a.sendingDomains.remove(id)
	if !found {
		writeError(w, r, 404, emailDomainNotFound(id))
		return
	}
	a.stub.logf("sending domain %s removed", e.Domain)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) unknownEmailDomainRoute(w http.ResponseWriter, r *http.Request, _ string) {
	writeError(w, r, 404, werrors.New("NOT_FOUND", "No such route.", "Check the method and path against the sending domain routes in the API reference.", nil))
}

func (d *emailDomains) list() []emailDomain {
	d.mu.Lock()
	defer d.mu.Unlock()
	return emailDomainsByName(d.items)
}

func (d *emailDomains) get(id string) (emailDomain, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return emailDomainByID(d.items, id)
}

func (d *emailDomains) register(name, app, id string, at time.Time) (emailDomain, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	existing, existed := emailDomainNamed(d.items, name)
	made := pendingEmailDomain(id, name, app, at)
	d.items = keptEmailDomain(d.items, made, existed)
	return preferred(existing, made, existed), !existed
}

func (d *emailDomains) check(id string, now time.Time) (emailDomain, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	current, found := emailDomainByID(d.items, id)
	next := checkedEmailDomain(current, now)
	d.items = replacedEmailDomain(d.items, next, found)
	return next, found
}

func (d *emailDomains) remove(id string) (emailDomain, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	current, found := emailDomainByID(d.items, id)
	d.items = withoutEmailDomain(d.items, id)
	return current, found
}
