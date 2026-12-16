package ownsignin

import (
	"regexp"

	"github.com/whisk-run/contract/routes"
	"github.com/whisk-run/contract/sourcepath"
)

const (
	Rule = "W106"
	Code = "OWN_SIGNIN_NOT_PROMOTED"
)

func Keeps(public []string) bool { return routes.CoversAll(public) }

func Warn(public []string, asksPassword, promoted, shop bool) bool {
	return asksPassword && !promoted && !shop && Keeps(public)
}

var PasswordPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\btype\s*[=:]\s*\{?\s*["'` + "`" + `]?password\b`),
	regexp.MustCompile(`\.type\s*=\s*["'` + "`" + `]password["'` + "`" + `]`),
	regexp.MustCompile(`\b(?:PasswordField|PasswordInput)\b`),
}

func AsksPassword(content []byte) bool {
	for _, re := range PasswordPatterns {
		if re.Match(content) {
			return true
		}
	}
	return false
}

func Page(p string) bool { return sourcepath.Page(p) }

func Shop(commerce string) bool { return commerce == "medusa" }

func Message(app string) string {
	return "Every route of " + app + " is public (routes.public covers /**) and it asks for a password, so it runs its own sign-in, which only a Promoted app may do; it still deploys."
}

func Fix(app, promote string) string {
	return "If " + app + " must keep its own sign-in, ask an owner or billing contact to make it a Promoted app at " + promote + " (it is charged, so it is their choice). Otherwise remove the password field and list under routes.public only the routes that must be public, and the platform signs people in."
}
