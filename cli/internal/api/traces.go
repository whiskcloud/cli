package api

import (
	"github.com/whisk-run/contract/apitypes"
)

type TraceSummary = apitypes.TraceSummary

type TraceUsage = apitypes.TraceUsage

type TraceList = apitypes.TraceList

type SpanEvent = apitypes.TraceEvent

type Span = apitypes.TraceSpan

type Trace = apitypes.TraceDetail

type TraceQuery struct {
	Env   string
	Since string
	Until string
	Q     string
	MinMS int64
	Sort  string
	Limit int
}
