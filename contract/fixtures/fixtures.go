package fixtures

import "embed"

//go:embed all:deliveries all:graphs all:manifests all:webhooks
var FS embed.FS
