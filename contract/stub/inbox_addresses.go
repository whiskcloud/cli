//purity:shell
package stub

import (
	"errors"
	"io"
	"net/http"

	"time"

	"github.com/whisk-run/contract/inbound"

	werrors "github.com/whisk-run/contract/errors"
)

func (a *api) inboxAddresses(w http.ResponseWriter, r *http.Request, rest string) {
	if err := serviceAuth(r, a.stub.serviceToken); err != nil {
		failWith(w, r, err)
		return
	}
	if a.stub.manifest.Inbox == nil {
		writeError(w, r, 404, werrors.New("INBOX_NOT_DECLARED", "This app declares no inbox, so it receives no email.",
			"Add inbox: with handler: /inbound/email (or the route of your choice) to whisk.yaml and restart whisk dev.", nil))
		return
	}
	map[string]apiHandler{
		"list":    a.listAddresses,
		"add":     a.addAddress,
		"remove":  a.removeAddress,
		"unknown": a.proxyAddresses,
	}[addressAction(r.Method, rest)](w, r, rest)
}

func (a *api) proxyAddresses(w http.ResponseWriter, r *http.Request, _ string) { a.proxyInngest(w, r) }

func (a *api) listAddresses(w http.ResponseWriter, r *http.Request, _ string) {
	q := r.URL.Query()
	list, next := addressPage(a.stub.store.addressList(), q.Get("name"), q.Get("cursor"), inbound.AddressPage)
	writeJSON(w, 200, map[string]any{"addresses": list, "next_cursor": next})
}

func (a *api) addAddress(w http.ResponseWriter, r *http.Request, _ string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<12))
	if err != nil {
		failWith(w, r, err)
		return
	}
	req, err := requestedAddress(body)
	if err != nil {
		failWith(w, r, err)
		return
	}
	made, err := a.stub.store.addAddress(req, a.stub.manifest.Name, time.Now().UTC())
	if err != nil {
		failWith(w, r, err)
		return
	}
	a.stub.logf("inbox: address %s receives at %s", made.Name, made.Addresses[0])
	writeJSON(w, 201, made)
}

func (a *api) removeAddress(w http.ResponseWriter, r *http.Request, rest string) {
	if err := a.stub.store.removeAddress(rest[1:]); err != nil {
		failWith(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *store) addressList() []stubAddress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addresses
}

func (s *store) addAddress(req addressRequest, app string, at time.Time) (stubAddress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := addressError(s.addresses, req)
	made := namedAddress(newULID(), req.Name, req.Label, app, at)
	s.addresses = keepAddress(s.addresses, made, err)
	return made, err
}

func (s *store) removeAddress(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept, err := withoutAddress(s.addresses, id)
	s.addresses = kept
	return err
}

func failWith(w http.ResponseWriter, r *http.Request, err error) {
	var se stubError
	if errors.As(err, &se) {
		writeError(w, r, se.status, se.body)
		return
	}
	writeError(w, r, 500, werrors.New("INVALID_REQUEST", err.Error(), "Try again.", nil))
}
