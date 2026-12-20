package apitypes

type DeployUnit struct {
	Digest  string   `json:"digest"`
	Image   string   `json:"image"`
	Run     string   `json:"run"`
	Secrets string   `json:"secrets"`
	Earlier string   `json:"earlier,omitempty"`
	Matches string   `json:"matches,omitempty"`
	Differs []string `json:"differs,omitempty"`
}

var _ = more.addWire(DeployUnit{})
