package whisk

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/whisk-run/cli/internal/output"
)

const MaxDisplayName = 60

func displayNameProblem(name string) string {
	switch {
	case name == "":
		return "The display name cannot be empty."
	case len([]rune(name)) > MaxDisplayName:
		return fmt.Sprintf("The display name is over %d characters.", MaxDisplayName)
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		return "The display name holds a control character."
	}
	return ""
}

func displayNameRefusal(name string) *output.Error {
	problem := displayNameProblem(name)
	if problem == "" {
		return nil
	}
	return output.New("INVALID_REQUEST", problem, fmt.Sprintf("Pass a name of 1 to %d characters, such as \"Job Tracker\".", MaxDisplayName), nil)
}
