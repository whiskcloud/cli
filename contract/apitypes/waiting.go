package apitypes

import "time"

type Waiting struct {
	Count     int             `json:"count"`
	Apps      []AppWaiting    `json:"apps"`
	Deploys   []DeployWaiting `json:"deploys"`
	Approvals []Approval      `json:"approvals"`
	Requests  []PersonRequest `json:"requests"`
}

type AppWaiting struct {
	App         App          `json:"app"`
	Connections []Connection `json:"connections"`
	Secrets     []Secret     `json:"secrets"`
}

type DeployWaiting struct {
	ID        string        `json:"id"`
	App       string        `json:"app"`
	AppName   string        `json:"app_name"`
	Grants    []GrantNeeded `json:"grants"`
	CreatedAt time.Time     `json:"created_at"`
}

var _ = more.addWire(Waiting{}, AppWaiting{}, DeployWaiting{})
