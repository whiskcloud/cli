package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	ListErrors     = New[ListErrorsQuery, apitypes.List[apitypes.ErrorGroup]]("GET /v1/orgs/{org}/apps/{app}/errors")
	GetError       = New[None, apitypes.ErrorSample]("GET /v1/orgs/{org}/apps/{app}/errors/{id}")
	SetErrorStatus = New[apitypes.SetErrorStatusRequest, apitypes.ErrorStatusSet]("POST /v1/orgs/{org}/apps/{app}/errors/{id}")
	GetLogs        = New[GetLogsQuery, apitypes.LogPage]("GET /v1/orgs/{org}/apps/{app}/logs")
	GetLogHours    = New[GetLogHoursQuery, apitypes.LogHours]("GET /v1/orgs/{org}/apps/{app}/logs/hours")

	_ = public.Add(ListErrors, GetError, SetErrorStatus, GetLogs, GetLogHours)
)

type ListErrorsQuery struct {
	Limit  int    `query:"limit"`
	Q      string `query:"q"`
	Since  string `query:"since"`
	Status string `query:"status"`
}

type GetLogsQuery struct {
	Env        string `query:"env"`
	Limit      int    `query:"limit"`
	Partial    string `query:"partial"`
	Q          string `query:"q"`
	Since      string `query:"since"`
	Stream     string `query:"stream"`
	StreamName string `query:"stream_name"`
	Until      string `query:"until"`
}

type GetLogHoursQuery struct {
	Hours int `query:"hours"`
}
