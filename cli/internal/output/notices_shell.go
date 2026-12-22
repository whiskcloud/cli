//purity:shell

package output

import (
	"fmt"
	"slices"
)

func (n *SecurityNotices) Add(v string) {
	deaf := unheard(n, v)
	if deaf {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	known := slices.Contains(n.seen, v)
	if known {
		return
	}
	n.seen = slices.Concat(n.seen, []string{v})
}

func (n *SecurityNotices) All() []string {
	if n == nil {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Concat(n.seen)
}

func (u *UpdateCheck) SetLatest(v string) {
	u.mu.Lock()
	u.latest = v
	u.mu.Unlock()
}

func (u *UpdateCheck) Notice() map[string]any {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	latest := u.latest
	u.mu.Unlock()
	return updateNotice(u.Current, latest)
}

func (u *UpdateCheck) Sentence() string {
	n := u.Notice()
	if n == nil {
		return ""
	}
	return fmt.Sprintf("whisk %s is available (this is %s). Run whisk update.", n["latest"], u.Current)
}
