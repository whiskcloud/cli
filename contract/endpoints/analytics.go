package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	GetAnalytics         = New[GetAnalyticsQuery, apitypes.AppAnalytics]("GET /v1/orgs/{org}/apps/{app}/analytics")
	GetAnalyticsVisitors = New[GetAnalyticsVisitorsQuery, apitypes.AppVisitors]("GET /v1/orgs/{org}/apps/{app}/analytics/visitors")
	GetAnalyticsVisitor  = New[GetAnalyticsVisitorQuery, apitypes.AnalyticsVisitorSteps]("GET /v1/orgs/{org}/apps/{app}/analytics/visitors/{visitor}")
	GetAnalyticsChart    = New[GetAnalyticsChartQuery, apitypes.AnalyticsChart]("GET /v1/orgs/{org}/apps/{app}/analytics/chart")
	GetAnalyticsFunnel   = New[GetAnalyticsFunnelQuery, apitypes.AnalyticsFunnel]("GET /v1/orgs/{org}/apps/{app}/analytics/funnel")
	GetAnalyticsTable    = New[GetAnalyticsTableQuery, apitypes.AnalyticsTable]("GET /v1/orgs/{org}/apps/{app}/analytics/table")
	GetAnalyticsChanges  = New[GetAnalyticsChangesQuery, apitypes.AnalyticsChanges]("GET /v1/orgs/{org}/apps/{app}/analytics/changes")
	GetTraffic           = New[TrafficQuery, apitypes.AppTraffic]("GET /v1/orgs/{org}/apps/{app}/analytics/traffic")
	GetTrafficRequests   = New[TrafficQuery, apitypes.AppTrafficRequests]("GET /v1/orgs/{org}/apps/{app}/analytics/traffic/requests")

	_ = public.Add(GetAnalytics, GetAnalyticsVisitors, GetAnalyticsVisitor, GetAnalyticsChart, GetAnalyticsFunnel, GetAnalyticsTable, GetAnalyticsChanges, GetTraffic, GetTrafficRequests)
)

type GetAnalyticsQuery struct {
	Browser string `query:"browser"`
	City    string `query:"city"`
	Country string `query:"country"`
	Device  string `query:"device"`
	OS      string `query:"os"`
	Region  string `query:"region"`
	Compare string `query:"compare"`
	By      string `query:"by"`
	Event   string `query:"event"`
	From    string `query:"from"`
	Limit   int    `query:"limit"`
	Page    string `query:"page"`
	Period  string `query:"period"`
	Source  string `query:"source"`
	To      string `query:"to"`
	Tz      string `query:"tz"`
}

type GetAnalyticsVisitorsQuery struct {
	Browser string `query:"browser"`
	City    string `query:"city"`
	Country string `query:"country"`
	Device  string `query:"device"`
	OS      string `query:"os"`
	Region  string `query:"region"`
	Cursor  int    `query:"cursor"`
	Event   string `query:"event"`
	From    string `query:"from"`
	Limit   int    `query:"limit"`
	Page    string `query:"page"`
	Period  string `query:"period"`
	Source  string `query:"source"`
	To      string `query:"to"`
	Tz      string `query:"tz"`
}

type GetAnalyticsChartQuery struct {
	Browser string `query:"browser"`
	City    string `query:"city"`
	Country string `query:"country"`
	Device  string `query:"device"`
	OS      string `query:"os"`
	Region  string `query:"region"`
	Compare string `query:"compare"`
	By      string `query:"by"`
	Event   string `query:"event"`
	From    string `query:"from"`
	Measure string `query:"measure"`
	Page    string `query:"page"`
	Period  string `query:"period"`
	Source  string `query:"source"`
	To      string `query:"to"`
	Tz      string `query:"tz"`
}

type GetAnalyticsFunnelQuery struct {
	Event  string   `query:"event"`
	From   string   `query:"from"`
	Page   string   `query:"page"`
	Period string   `query:"period"`
	Source string   `query:"source"`
	Step   []string `query:"step"`
	To     string   `query:"to"`
	Tz     string   `query:"tz"`
}

type GetAnalyticsVisitorQuery struct {
	Browser string `query:"browser"`
	City    string `query:"city"`
	Country string `query:"country"`
	Device  string `query:"device"`
	OS      string `query:"os"`
	Region  string `query:"region"`
	Event   string `query:"event"`
	From    string `query:"from"`
	Page    string `query:"page"`
	Period  string `query:"period"`
	Source  string `query:"source"`
	To      string `query:"to"`
	Tz      string `query:"tz"`
}

type TrafficQuery struct {
	Address   string `query:"address"`
	Agent     string `query:"agent"`
	By        string `query:"by"`
	Cached    string `query:"cached"`
	Country   string `query:"country"`
	EdgeCache string `query:"edge_cache"`
	External  string `query:"external"`
	From      string `query:"from"`
	Host      string `query:"host"`
	Kind      string `query:"kind"`
	Limit     int    `query:"limit"`
	Method    string `query:"method"`
	Network   string `query:"network"`
	Order     string `query:"order"`
	Pages     string `query:"pages"`
	Path      string `query:"path"`
	Period    string `query:"period"`
	Query     string `query:"query"`
	Referer   string `query:"referer"`
	Source    string `query:"source"`
	Status    int    `query:"status"`
	To        string `query:"to"`
	Tz        string `query:"tz"`
	UserAgent string `query:"user_agent"`
	UserId    string `query:"user_id"`
}

type GetAnalyticsTableQuery struct {
	Browser string `query:"browser"`
	By      string `query:"by"`
	City    string `query:"city"`
	Compare string `query:"compare"`
	Country string `query:"country"`
	Device  string `query:"device"`
	Event   string `query:"event"`
	Format  string `query:"format"`
	From    string `query:"from"`
	Limit   int    `query:"limit"`
	OS      string `query:"os"`
	Page    string `query:"page"`
	Period  string `query:"period"`
	Region  string `query:"region"`
	Source  string `query:"source"`
	To      string `query:"to"`
	Tz      string `query:"tz"`
}

type GetAnalyticsChangesQuery struct {
	Browser string `query:"browser"`
	City    string `query:"city"`
	Compare string `query:"compare"`
	Country string `query:"country"`
	Device  string `query:"device"`
	Event   string `query:"event"`
	From    string `query:"from"`
	OS      string `query:"os"`
	Page    string `query:"page"`
	Period  string `query:"period"`
	Region  string `query:"region"`
	Source  string `query:"source"`
	To      string `query:"to"`
	Tz      string `query:"tz"`
}
