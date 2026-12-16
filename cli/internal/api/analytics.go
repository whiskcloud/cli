package api

import (
	"context"
	"strconv"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

type AppAnalytics = apitypes.AppAnalytics

type AnalyticsCount = apitypes.AnalyticsCount

type AnalyticsCrawler = apitypes.AnalyticsCrawler

type AnalyticsFilters = apitypes.AnalyticsFilters

type AnalyticsRow = apitypes.AnalyticsRow

type AppVisitors = apitypes.AppVisitors

type AnalyticsVisitor = apitypes.AnalyticsVisitor

type AnalyticsStep = apitypes.AnalyticsStep

type AnalyticsVisitorSteps = apitypes.AnalyticsVisitorSteps

type AnalyticsQuery struct {
	Period, From, To, TZ string
	Source, Page, Event  string
	By                   string
	Limit                int
}

func (q AnalyticsQuery) reading() AnalyticsQuery {
	if q.Period == "" && q.From == "" && q.To == "" {
		q.Period = "7d"
	}
	return q
}

func (q TrafficQuery) declared(list bool) endpoints.TrafficQuery {
	r := q.Reading.reading()
	f := q.Filters
	return endpoints.TrafficQuery{Period: r.Period, From: r.From, To: r.To, Tz: r.TZ, By: lo.Ternary(list, "", q.By), Cached: q.Cached,
		Status: q.Status, Limit: max(q.Limit, 0),
		Address: f["address"], Agent: f["agent"], Country: f["country"], EdgeCache: f["edge_cache"], Host: f["host"], Kind: f["kind"],
		Method: f["method"], Network: f["network"], Path: f["path"], Query: f["query"], Referer: f["referer"], Source: f["source"],
		UserAgent: f["user_agent"], UserId: f["user_id"]}
}

func (c *Client) Analytics(ctx context.Context, org, app string, q AnalyticsQuery) (AppAnalytics, error) {
	r := q.reading()
	return Send(ctx, c, endpoints.GetAnalytics, endpoints.GetAnalyticsQuery{Period: r.Period, From: r.From, To: r.To, Tz: r.TZ,
		Source: r.Source, Page: r.Page, Event: r.Event, By: r.By, Limit: max(r.Limit, 0)}, org, app)
}

func (c *Client) Visitors(ctx context.Context, org, app string, q AnalyticsQuery, cursor string) (AppVisitors, error) {
	r := q.reading()
	at := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil {
			return AppVisitors{}, &Error{Code: "INVALID_REQUEST", Message: "The visitors cursor " + strconv.Quote(cursor) + " is not one the API gave.", Fix: "Send the next_cursor of the page before, or none for the first."}
		}
		at = n
	}
	return Send(ctx, c, endpoints.GetAnalyticsVisitors, endpoints.GetAnalyticsVisitorsQuery{Period: r.Period, From: r.From, To: r.To, Tz: r.TZ,
		Source: r.Source, Page: r.Page, Event: r.Event, Limit: max(r.Limit, 0), Cursor: at}, org, app)
}

func (c *Client) VisitorSteps(ctx context.Context, org, app, id string, q AnalyticsQuery) (AnalyticsVisitorSteps, error) {
	r := q.reading()
	return Send(ctx, c, endpoints.GetAnalyticsVisitor, endpoints.GetAnalyticsVisitorQuery{Period: r.Period, From: r.From, To: r.To, Tz: r.TZ}, org, app, id)
}

type AppCrawlers = apitypes.AppCrawlers

type CrawlerSummary = apitypes.CrawlerSummary

type CrawlerPage = apitypes.CrawlerPage

type CrawlerJourney = apitypes.CrawlerJourney

type CrawlerJourneyDetail = apitypes.CrawlerJourneyDetail

func (c *Client) Crawlers(ctx context.Context, org, app, period, crawler, status string) (AppCrawlers, error) {
	return Send(ctx, c, endpoints.GetCrawlers, endpoints.GetCrawlersQuery{Period: period, Crawler: crawler, Status: status}, org, app)
}

type AppTraffic = apitypes.AppTraffic

type TrafficRow = apitypes.TrafficRow

type AppTrafficRequests = apitypes.AppTrafficRequests

type TrafficRequest = apitypes.TrafficRequest

type TrafficQuery struct {
	Reading       AnalyticsQuery
	By            string
	Filters       map[string]string
	Cached        string
	Status, Limit int
}
