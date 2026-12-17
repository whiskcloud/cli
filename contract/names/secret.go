package names

import "regexp"

const SecretPattern = `[A-Z][A-Z0-9_]{1,63}`

var SecretName = regexp.MustCompile(`^` + SecretPattern + `$`)
