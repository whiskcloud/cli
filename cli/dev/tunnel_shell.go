//purity:shell

package dev

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"sync/atomic"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/run"
)

func Tunnel(ctx context.Context, o TunnelOptions) (int, error) {
	limited, cancel := context.WithTimeout(ctx, orElse(o.Lifetime, TunnelLifetime))
	defer cancel()

	known, err := o.Deliveries(limited)
	if err != nil {
		return 0, err
	}
	seen := lo.SliceToMap(known, func(d Delivery) (string, bool) { return d.ID, true })

	var forwarded atomic.Int64
	run.Every(limited, "webhook tunnel", orElse(o.Every, TunnelInterval), tunnelRun, func(ctx context.Context) error {
		list, err := o.Deliveries(ctx)
		if err != nil {
			if ctx.Err() == nil {
				fmt.Fprintf(o.Log, "tunnel: reading deliveries: %v\n", err)
			}
			return nil
		}
		for _, d := range NewDeliveries(list, seen) {
			seen[d.ID] = true
			status, err := o.Post(ctx, d)
			if err != nil && ctx.Err() != nil {
				return nil
			}
			if err != nil {
				fmt.Fprintf(o.Log, "tunnel: %s -> %s: %v\n", d.ID, o.Handler, err)
				continue
			}
			forwarded.Add(1)
			fmt.Fprintf(o.Log, "tunnel: %s -> %s %d\n", d.ID, o.Handler, status)
		}
		return nil
	})
	return int(forwarded.Load()), nil
}

func PostDelivery(ctx context.Context, client *http.Client, target, handler string, d Delivery) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, deliveryURL(target, handler), bytes.NewReader([]byte(d.Body)))
	if err != nil {
		return 0, err
	}
	for _, k := range slices.Sorted(maps.Keys(d.Headers)) {
		req.Header.Set(k, d.Headers[k])
	}
	req.Header.Set("X-Whisk-Webhook-Id", d.ID)
	req.Header.Set("X-Whisk-Delivery", "tunnel")
	untyped := req.Header.Get("Content-Type") == ""
	if untyped {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	return res.StatusCode, nil
}
