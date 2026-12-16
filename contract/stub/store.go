package stub

import (
	"sort"
	"sync"
	"time"
)

type webhookEvent struct {
	ID             string            `json:"id"`
	Source         string            `json:"source"`
	ReceivedAt     time.Time         `json:"received_at"`
	Headers        map[string]string `json:"headers"`
	Body           []byte            `json:"-"`
	BodyText       string            `json:"body"`
	Verified       bool              `json:"verified"`
	Reason         string            `json:"reason,omitempty"`
	DeliveryStatus string            `json:"delivery_status"`
	Attempts       int               `json:"attempts"`
	LastStatus     int               `json:"last_status,omitempty"`
	seq            uint64
}

type approval struct {
	ID          string         `json:"id"`
	To          string         `json:"to"`
	Title       string         `json:"title"`
	Data        any            `json:"data"`
	Function    string         `json:"function,omitempty"`
	RunID       string         `json:"run_id,omitempty"`
	RequestedAt time.Time      `json:"requested_at"`
	Status      string         `json:"status"`
	Decision    map[string]any `json:"decision,omitempty"`
	seq         uint64
}

type store struct {
	mu        sync.Mutex
	events    map[string]*webhookEvent
	approvals map[string]*approval
	mails     []*sentMail
	domains   *domains
	files     map[string]*stubFile
	addresses []stubAddress
	seq       uint64
}

func newStore() *store {
	return &store{events: map[string]*webhookEvent{}, approvals: map[string]*approval{}, domains: newDomains(), files: map[string]*stubFile{}, addresses: []stubAddress{}}
}

func (s *store) putMail(m *sentMail) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mails = append(s.mails, m)
	if len(s.mails) > maxSent {
		s.mails = s.mails[len(s.mails)-maxSent:]
	}
}

func (s *store) mailList() []*sentMail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*sentMail, 0, len(s.mails))
	for i := len(s.mails) - 1; i >= 0; i-- {
		out = append(out, s.mails[i])
	}
	return out
}

func (s *store) mail(id string) (*sentMail, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.mails {
		if m.ID == id {
			return m, true
		}
	}
	return nil, false
}

func (s *store) putFile(f *stubFile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[f.ID] = f
}

func (s *store) file(id string) (*stubFile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[id]
	return f, ok
}

func (s *store) putEvent(e *webhookEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	e.seq = s.seq
	s.events[e.ID] = e
}

func (s *store) event(id string) (*webhookEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.events[id]
	return e, ok
}

func (s *store) eventsFor(source string) []webhookEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []webhookEvent
	for _, e := range s.events {
		if e.Source == source {
			out = append(out, *e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ReceivedAt.Equal(out[j].ReceivedAt) {
			return out[i].ReceivedAt.Before(out[j].ReceivedAt)
		}
		return out[i].seq < out[j].seq
	})
	return out
}

func (s *store) putApproval(a *approval) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.approvals[a.ID]; !exists {
		s.seq++
		a.seq = s.seq
		s.approvals[a.ID] = a
	}
}

func (s *store) approval(id string) (*approval, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.approvals[id]
	return a, ok
}

func (s *store) decide(id string, decision map[string]any) (*approval, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.approvals[id]
	if !ok || a.Status != "pending" {
		return a, false
	}
	a.Status, _ = decision["decision"].(string)
	a.Decision = decision
	return a, true
}

func (s *store) approvalList(status string) []approval {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []approval
	for _, a := range s.approvals {
		if status == "" || a.Status == status {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].RequestedAt.Equal(out[j].RequestedAt) {
			return out[i].RequestedAt.Before(out[j].RequestedAt)
		}
		return out[i].seq < out[j].seq
	})
	return out
}
