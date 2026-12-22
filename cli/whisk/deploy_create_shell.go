//purity:shell

package whisk

import (
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/contract/endpoints"
)

func runFirstDeploy(s *session, opts deployOptions) error {
	drafts := s.draftsFirst(opts)
	if drafts {
		return s.deployDraft(opts)
	}
	if err := s.createOnFirstDeploy(); err != nil {
		return err
	}
	return runDeploy(s, opts)
}

func (s *session) createOnFirstDeploy() error {
	_, bound, loadErr := config.LoadBinding(s.env.Dir)
	create := deployCreates(s.appFlag, bound, loadErr)
	if !create {
		return nil
	}
	adopted, err := s.adoptDraft()
	if err != nil || adopted {
		return err
	}
	m, err := loadManifest(s.env.Dir)
	if err != nil {
		return err
	}
	created, err := createApp(s, m.Name)
	if err != nil {
		return s.explainCreateRefusal(m.Name, err)
	}
	if err := config.SaveBinding(s.env.Dir, deployBinding(created, s.cfg.API)); err != nil {
		return err
	}
	s.printer.Progress("%s", createdText(created))
	return nil
}

func (s *session) explainCreateRefusal(slug string, err error) error {
	org, orgErr := s.org()
	if orgErr != nil {
		return err
	}
	client, _, clientErr := s.client()
	if clientErr != nil {
		return err
	}
	_, getErr := api.Call(s.ctx, client, endpoints.GetApp, org, slug)
	if getErr == nil {
		return appTakenError(org, slug)
	}
	return err
}
