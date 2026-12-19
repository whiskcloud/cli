package endpoints

import (
	"github.com/whisk-run/contract/apitypes"
)

var (
	ChangeWhiskYAML = New[apitypes.WhiskYAMLChange, apitypes.WhiskYAMLChanged]("PATCH /v1/orgs/{org}/apps/{app}/whisk-yaml")

	_ = public.Add(ChangeWhiskYAML)
)
