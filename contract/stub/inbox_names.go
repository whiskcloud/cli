package stub

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/inbound"
	"github.com/whisk-run/contract/over"
)

type stubAddress struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Label     string    `json:"label"`
	Addresses []string  `json:"addresses"`
	CreatedAt time.Time `json:"created_at"`
}

type addressRequest struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

func addressAction(method, rest string) string {
	switch {
	case rest == "" && method == http.MethodGet:
		return "list"
	case rest == "" && method == http.MethodPost:
		return "add"
	case len(rest) > 1 && method == http.MethodDelete:
		return "remove"
	}
	return "unknown"
}

type stubError struct {
	status int
	body   werrors.Body
}

func (e stubError) Error() string { return e.body.Error.Code }

func serviceAuth(r *http.Request, token string) error {
	if r.Header.Get("Authorization") == "" || r.Header.Get("Authorization") != "Bearer "+token {
		return stubError{401, authRequired("Named addresses need the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN.")}
	}
	return nil
}

func addressError(list []stubAddress, req addressRequest) error {
	if body, status := addressProblem(list, req); status != 0 {
		return stubError{status, body}
	}
	return nil
}

func addressProblem(list []stubAddress, req addressRequest) (werrors.Body, int) {
	switch {
	case !inbound.ValidName(req.Name):
		return werrors.New("INBOX_ADDRESS_INVALID", "An address name is lower-case letters, digits and hyphens, up to "+strconv.Itoa(inbound.MaxNameLength)+" characters.",
			"Send a name like northside or lab-2, with no dots, spaces or @.", map[string]any{"name": req.Name}), 400
	case !inbound.ValidLabel(req.Label):
		return werrors.New("INBOX_ADDRESS_INVALID", "A label is one line of up to "+strconv.Itoa(inbound.MaxLabelLength)+" characters.",
			"Send a shorter label on one line, such as Northside agency.", map[string]any{"label": req.Label}), 400
	case slices.ContainsFunc(list, func(a stubAddress) bool { return a.Name == req.Name }):
		return werrors.New("INBOX_ADDRESS_TAKEN", "This app already has an address named "+req.Name+".",
			"List the app's addresses and use the one it has, or pick another name.", map[string]any{"name": req.Name}), 409
	case len(list) >= inbound.MaxNames:
		return werrors.New("INBOX_ADDRESS_LIMIT", "An app has at most "+strconv.Itoa(inbound.MaxNames)+" addresses.",
			"Remove addresses the app no longer uses, or tell one address's mail apart by its tag (name+tag@…).", map[string]any{"limit": inbound.MaxNames}), 409
	}
	return werrors.Body{}, 0
}

func withAddress(list []stubAddress, a stubAddress) []stubAddress {
	return slices.Concat(list, []stubAddress{a})
}

func withoutAddress(list []stubAddress, id string) ([]stubAddress, error) {
	kept := append([]stubAddress{}, over.Keep(list, func(a stubAddress) bool { return a.ID != id })...)
	if len(kept) == len(list) {
		return list, stubError{404, werrors.New("NOT_FOUND", "The address was not found.", "List the app's addresses for their ids.", nil)}
	}
	return kept, nil
}

func namedAddress(id, name, label, app string, at time.Time) stubAddress {
	return stubAddress{ID: id, Name: name, Label: label, Addresses: []string{inbound.NamedAddress(name, app, "dev", stubDomain)}, CreatedAt: at}
}

func keepAddress(list []stubAddress, made stubAddress, err error) []stubAddress {
	if err != nil {
		return list
	}
	return withAddress(list, made)
}

func requestedAddress(body []byte) (addressRequest, error) {
	var req addressRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return req, stubError{400, werrors.New("INVALID_REQUEST", "The body is not JSON.", `Send {"name": "northside", "label": "Northside agency"}.`, nil)}
	}
	return req, nil
}

func addressPage(list []stubAddress, name, cursor string, limit int) ([]stubAddress, string) {
	sorted := slices.SortedFunc(slices.Values(list), func(a, b stubAddress) int { return strings.Compare(a.Name, b.Name) })
	kept := over.Keep(sorted, func(a stubAddress) bool { return a.Name == name || (name == "" && a.Name > cursor) })
	if len(kept) <= limit {
		return kept, ""
	}
	return kept[:limit], kept[limit-1].Name
}
