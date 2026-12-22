package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	OrgChanges = New[OrgChangesQuery, apitypes.Page[apitypes.Deploy]]("GET /v1/orgs/{org}/changes")

	_ = public.Add(OrgChanges)
)

type OrgChangesQuery struct {
	App    string `query:"app"`
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit"`
}
