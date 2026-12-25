package stub

import (
	"time"

	"github.com/whisk-run/contract/inbound"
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

func (s *stub) handlerFor(source string) (string, bool) {
	if w, ok := s.manifest.WebhookByName(source); ok {
		return w.Handler, true
	}
	if s.manifest.Inbox != nil && source == inbound.SourceName {
		return s.manifest.Inbox.Handler, true
	}
	return "", false
}

func storedEvent(e *webhookEvent) webhookEvent {
	if e == nil {
		return webhookEvent{}
	}
	return *e
}
