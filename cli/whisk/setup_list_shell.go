//purity:shell

package whisk

import (
	"net/http"
	"time"
)

func (s *session) setupOf(appURL string) (map[string]any, []string) {
	m, err := loadManifest(s.env.Dir)
	path := setupPathOf(m, err, appURL)
	return s.fetchSetup(path, appURL, path != "")
}

func (s *session) fetchSetup(path, appURL string, wanted bool) (map[string]any, []string) {
	if !wanted {
		return nil, nil
	}
	token, key, err := s.callCredential()
	if err != nil {
		return nil, nil
	}
	u, err := callTarget(appURL, path)
	if err != nil {
		return nil, nil
	}
	a, _, err := s.sendCall(callHTTPClient(30*time.Second), http.MethodGet, u, http.Header{}, nil, token, key, 30*time.Second)
	usable := setupAnswerUsable(a, err)
	if !usable {
		return nil, nil
	}
	return setupView(path, a.Body)
}
