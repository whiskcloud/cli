package dev

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
)

type Delivery struct {
	ID         string
	ReceivedAt time.Time
	Verified   bool
	Headers    map[string]string
	Body       string
}

type TunnelOptions struct {
	Source     string
	Handler    string
	Target     string
	Lifetime   time.Duration
	Every      time.Duration
	Deliveries func(ctx context.Context) ([]Delivery, error)
	Post       func(ctx context.Context, d Delivery) (int, error)
	Log        io.Writer
}

const (
	TunnelLifetime = time.Hour
	TunnelInterval = 2 * time.Second
	TunnelBacklog  = 100
)

const tunnelRun = 10 * time.Minute

func orElse(set, fallback time.Duration) time.Duration {
	if set <= 0 {
		return fallback
	}
	return set
}

func NewDeliveries(list []Delivery, seen map[string]bool) []Delivery {
	fresh := lo.Filter(list, func(d Delivery, _ int) bool { return !seen[d.ID] && d.Verified })
	return slices.SortedStableFunc(slices.Values(fresh), func(a, b Delivery) int {
		return cmp.Or(a.ReceivedAt.Compare(b.ReceivedAt), strings.Compare(a.ID, b.ID))
	})
}

func deliveryURL(target, handler string) string {
	return strings.TrimRight(target, "/") + "/" + strings.TrimLeft(handler, "/")
}
