package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	ListAppLinks   = New[None, apitypes.List[apitypes.AppLink]]("GET /v1/orgs/{org}/app-links")
	PutAppLink     = New[apitypes.PutAppLinkRequest, apitypes.AppLink]("POST /v1/orgs/{org}/app-links")
	ApproveAppLink = New[None, apitypes.AppLink]("POST /v1/orgs/{org}/app-links/{id}/approve")
	DeleteAppLink  = New[None, None]("DELETE /v1/orgs/{org}/app-links/{id}")

	_ = public.Add(ListAppLinks, PutAppLink, ApproveAppLink, DeleteAppLink)
)
