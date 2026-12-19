package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	AppHistory    = New[HistoryQuery, apitypes.AppHistory]("GET /v1/orgs/{org}/apps/{app}/history")
	LinkedHistory = New[HistoryQuery, apitypes.AppHistory]("GET /v1/orgs/{org}/apps/{app}/links/{target}/history")

	_ = public.Add(AppHistory, LinkedHistory)
)

type HistoryQuery struct {
	After string `query:"after"`
	Limit int    `query:"limit"`
}
