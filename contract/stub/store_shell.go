//purity:shell

package stub

func (s *store) putMail(m *sentMail) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mails = lastMails(s.mails, m)
}

func (s *store) mailList() []*sentMail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return newestMails(s.mails)
}

func (s *store) mail(id string) (*sentMail, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return mailByID(s.mails, id)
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
	s.seq = s.seq + 1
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
	return eventsFrom(s.events, source)
}

func (s *store) putApproval(a *approval) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exists := s.approvals[a.ID]
	if exists {
		return
	}
	s.seq = s.seq + 1
	a.seq = s.seq
	s.approvals[a.ID] = a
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
	open := stillPending(a, ok)
	if !open {
		return a, false
	}
	a.Status = decidedStatus(decision)
	a.Decision = decision
	return a, true
}

func (s *store) approvalList(status string) []approval {
	s.mu.Lock()
	defer s.mu.Unlock()
	return approvalsWith(s.approvals, status)
}
