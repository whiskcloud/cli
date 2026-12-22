//purity:shell

package whisk

import (
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) followed(client *api.Client, org, app, deployID string) (map[string]any, []string) {
	if !s.followsData && s.forkUpdate == nil {
		return nil, nil
	}
	d, err := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, deployID)
	if err != nil {
		return nil, nil
	}
	return followedFacts(localZone(), d)
}
