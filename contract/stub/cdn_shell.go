//purity:shell

package stub

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

func (a *api) cdnPurge(w http.ResponseWriter, r *http.Request) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("The CDN purge route needs the app's service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	var in apitypes.CdnPurgeRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(&in); err != nil {
		writeError(w, r, 400, werrors.New("INVALID_REQUEST", "The body is not JSON.", `Send {"paths": ["/entries/42"]}, or {} for everything.`, nil))
		return
	}
	if err := cdnPurgeProblem(in.Paths); err != nil {
		writeError(w, r, 400, *err)
		return
	}
	writeJSON(w, 200, apitypes.CdnPurge{Urls: []string{}})
}
