//purity:shell

package whisk

import (
	"context"
	"fmt"

	"github.com/samber/lo"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run"
)

func packagesEverywhere(ctx context.Context, client *api.Client) ([]orgPackages, error) {
	bounded, cancel := context.WithTimeout(ctx, elsewhereLimit)
	defer cancel()
	page, err := api.Call(bounded, client, endpoints.ListOrgs)
	if err != nil {
		return nil, err
	}
	asks := lo.Map(fixingOrgs(page.Items), func(slug string, _ int) *orgAsk { return &orgAsk{org: slug} })
	_ = run.Each(bounded, elsewhereAtOnce, asks, func(ctx context.Context, a *orgAsk) error { return a.ask(ctx, client) })
	return answeredOrgs(asks)
}

func (a *orgAsk) ask(ctx context.Context, client *api.Client) error {
	p, err := api.Call(ctx, client, endpoints.GetOrgPackages, a.org)
	if err != nil {
		a.err = fmt.Errorf("%s: %w", a.org, err)
		return nil
	}
	a.got = orgPackages{Org: a.org, Included: p.Included, Apps: p.Apps}
	return nil
}
