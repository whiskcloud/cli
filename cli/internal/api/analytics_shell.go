//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) Analytics(ctx context.Context, org, app string, r AnalyticsQuery) (AppAnalytics, error) {
	return Send(ctx, c, endpoints.GetAnalytics, endpoints.GetAnalyticsQuery{Period: r.period(), From: r.From, To: r.To, Tz: r.TZ,
		Source: r.Source, Page: r.Page, Event: r.Event, By: r.By, Limit: max(r.Limit, 0),
		Country: r.Country, Region: r.Region, City: r.City, Browser: r.Browser, OS: r.OS, Device: r.Device}, org, app)
}

func (c *Client) Visitors(ctx context.Context, org, app string, r AnalyticsQuery, cursor string) (AppVisitors, error) {
	at, err := visitorsCursor(cursor)
	if err != nil {
		return AppVisitors{}, err
	}
	return Send(ctx, c, endpoints.GetAnalyticsVisitors, endpoints.GetAnalyticsVisitorsQuery{Period: r.period(), From: r.From, To: r.To, Tz: r.TZ,
		Source: r.Source, Page: r.Page, Event: r.Event, Limit: max(r.Limit, 0), Cursor: at,
		Country: r.Country, Region: r.Region, City: r.City, Browser: r.Browser, OS: r.OS, Device: r.Device}, org, app)
}

func (c *Client) VisitorSteps(ctx context.Context, org, app, id string, r AnalyticsQuery) (AnalyticsVisitorSteps, error) {
	return Send(ctx, c, endpoints.GetAnalyticsVisitor, endpoints.GetAnalyticsVisitorQuery{Period: r.period(), From: r.From, To: r.To, Tz: r.TZ}, org, app, id)
}

func (c *Client) Crawlers(ctx context.Context, org, app, period, crawler, status string) (AppCrawlers, error) {
	return Send(ctx, c, endpoints.GetCrawlers, endpoints.GetCrawlersQuery{Period: period, Crawler: crawler, Status: status}, org, app)
}
