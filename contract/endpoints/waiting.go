package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	ListWaiting = New[None, apitypes.Waiting]("GET /v1/orgs/{org}/waiting")

	_ = public.Add(ListWaiting)
)
