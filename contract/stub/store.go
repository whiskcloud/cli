package stub

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/whisk-run/contract/over"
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

func lastMails(mails []*sentMail, m *sentMail) []*sentMail {
	all := slices.Concat(mails, []*sentMail{m})
	return all[max(len(all)-maxSent, 0):]
}

func newestMails(mails []*sentMail) []*sentMail {
	return over.MapAt(mails, func(i int, _ *sentMail) *sentMail { return mails[len(mails)-1-i] })
}

func mailByID(mails []*sentMail, id string) (*sentMail, bool) {
	for _, m := range mails {
		if m.ID == id {
			return m, true
		}
	}
	return nil, false
}

func eventsFrom(events map[string]*webhookEvent, source string) []webhookEvent {
	found := func(yield func(webhookEvent) bool) {
		for _, id := range slices.Sorted(maps.Keys(events)) {
			if e := events[id]; e.Source == source && !yield(*e) {
				return
			}
		}
	}
	return slices.SortedFunc(found, func(a, b webhookEvent) int {
		return cmp.Or(a.ReceivedAt.Compare(b.ReceivedAt), cmp.Compare(a.seq, b.seq))
	})
}

func stillPending(a *approval, found bool) bool { return found && a.Status == "pending" }

func decidedStatus(decision map[string]any) string {
	status, _ := decision["decision"].(string)
	return status
}

func approvalsWith(approvals map[string]*approval, status string) []approval {
	found := func(yield func(approval) bool) {
		for _, id := range slices.Sorted(maps.Keys(approvals)) {
			if a := approvals[id]; (status == "" || a.Status == status) && !yield(*a) {
				return
			}
		}
	}
	return slices.SortedFunc(found, func(a, b approval) int {
		return cmp.Or(a.RequestedAt.Compare(b.RequestedAt), cmp.Compare(a.seq, b.seq))
	})
}
