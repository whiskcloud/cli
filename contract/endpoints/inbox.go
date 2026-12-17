package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	GetInbox          = New[None, apitypes.Inbox]("GET /v1/orgs/{org}/apps/{app}/inbox")
	AddInboxDomain    = New[apitypes.InboxDomainRequest, apitypes.InboxDomain]("POST /v1/orgs/{org}/apps/{app}/inbox/domains")
	VerifyInboxDomain = New[None, apitypes.InboxDomain]("POST /v1/orgs/{org}/apps/{app}/inbox/domains/{id}/verify")
	DeleteInboxDomain = New[None, None]("DELETE /v1/orgs/{org}/apps/{app}/inbox/domains/{id}")

	ListInboxAddresses = New[ListInboxAddressesQuery, apitypes.InboxAddresses]("GET /v1/orgs/{org}/apps/{app}/inbox/addresses")
	AddInboxAddress    = New[apitypes.InboxAddressRequest, apitypes.InboxAddress]("POST /v1/orgs/{org}/apps/{app}/inbox/addresses")
	RemoveInboxAddress = New[None, None]("DELETE /v1/orgs/{org}/apps/{app}/inbox/addresses/{id}")

	_ = public.Add(GetInbox, AddInboxDomain, VerifyInboxDomain, DeleteInboxDomain, ListInboxAddresses, AddInboxAddress, RemoveInboxAddress)
)

type ListInboxAddressesQuery struct {
	Cursor string `query:"cursor"`
	Limit  int    `query:"limit"`
	Name   string `query:"name"`
}
