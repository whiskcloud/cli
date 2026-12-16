package stub

import (
	"context"
	"time"

	"github.com/whisk-run/contract/inbound"
	"github.com/whisk-run/contract/run"
)

type hooks struct {
	stub       *stub
	retryAfter []time.Duration
}

func newHooks(s *stub) *hooks {
	return &hooks{stub: s, retryAfter: []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}}
}

const deliveryTimeout = 5 * time.Minute

const postTimeout = 30 * time.Second

func (h *hooks) deliverLater(ctx context.Context, id string) {
	run.Detach(ctx, "webhook delivery", deliveryTimeout, func(ctx context.Context) error {
		h.deliver(ctx, id)
		return nil
	})
}

func (s *stub) handlerFor(source string) (string, bool) {
	if w, ok := s.manifest.WebhookByName(source); ok {
		return w.Handler, true
	}
	if s.manifest.Inbox != nil && source == inbound.SourceName {
		return s.manifest.Inbox.Handler, true
	}
	return "", false
}
