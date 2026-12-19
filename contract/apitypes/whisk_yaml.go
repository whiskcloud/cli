package apitypes

type WhiskYAMLChange struct {
	Set    map[string]any      `json:"set,omitempty"`
	Add    map[string][]string `json:"add,omitempty"`
	Remove map[string][]string `json:"remove,omitempty"`
}

type WhiskYAMLChanged struct {
	Commit   string   `json:"commit"`
	Changed  []string `json:"changed"`
	DeployID string   `json:"deploy_id,omitempty"`
}

var _ = more.addWire(WhiskYAMLChange{}, WhiskYAMLChanged{})
