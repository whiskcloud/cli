//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) Analytics(ctx context.Context, org, app string, q AnalyticsQuery) (AppAnalytics, error) {
	r := q.reading()
	return Send(ctx, c, endpoints.GetAnalytics, endpoints.GetAnalyticsQuery{Period: r.Period, From: r.From, To: r.To, Tz: r.TZ,
		Source: r.Source, Page: r.Page, Event: r.Event, By: r.By, Limit: max(r.Limit, 0),
		Country: r.Country, Region: r.Region, City: r.City, Browser: r.Browser, OS: r.OS, Device: r.Device}, org, app)
}

func (c *Client) Visitors(ctx context.Context, org, app string, q AnalyticsQuery, cursor string) (AppVisitors, error) {
	r := q.reading()
	at, err := visitorsCursor(cursor)
	if err != nil {
		return AppVisitors{}, err
	}
	return Send(ctx, c, endpoints.GetAnalyticsVisitors, endpoints.GetAnalyticsVisitorsQuery{Period: r.Period, From: r.From, To: r.To, Tz: r.TZ,
		Source: r.Source, Page: r.Page, Event: r.Event, Limit: max(r.Limit, 0), Cursor: at,
		Country: r.Country, Region: r.Region, City: r.City, Browser: r.Browser, OS: r.OS, Device: r.Device}, org, app)
}
