package output

import (
	stderrors "errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/errors"
)

const APIVersion = "v1"

const (
	ExitOK          = 0
	ExitError       = 1
	ExitNeedsHuman  = 2
	ExitValidation  = 3
	ExitAuth        = 4
	ExitUnavailable = 5
	ExitDeploy      = 6
)

type Error struct {
	Code    string
	Message string
	Fix     string
	Docs    string
	Details map[string]any
	Status  int
	Exit    int
}

func (e *Error) Error() string { return e.Message }

func New(code, message, fix string, details map[string]any) *Error {
	body := errors.New(code, message, fix, details)
	return &Error{Code: body.Error.Code, Message: body.Error.Message, Fix: body.Error.Fix, Docs: body.Error.Docs, Details: body.Error.Details}
}

func (e *Error) Body() map[string]any {
	return map[string]any{"error": map[string]any{
		"code": e.Code, "message": e.Message, "fix": e.Fix, "docs": e.docs(), "details": e.details(),
	}}
}

func (e *Error) details() map[string]any {
	if e.Details == nil {
		return map[string]any{}
	}
	return e.Details
}

func (e *Error) docs() string {
	if _, known := errors.Lookup(e.Code); e.Docs == "" && known {
		return errors.DocsBase + e.Code
	}
	return e.Docs
}

var exitByCode = map[string]int{
	"NEEDS_HUMAN":                     ExitNeedsHuman,
	"GRANT_NEEDED":                    ExitNeedsHuman,
	"CONFIRMATION_NEEDED":             ExitNeedsHuman,
	"MANIFEST_INVALID":                ExitValidation,
	"MANIFEST_UNKNOWN_KEY":            ExitValidation,
	"CONVENTIONS_VERSION_UNSUPPORTED": ExitValidation,
	"DOCTOR_FAILED":                   ExitValidation,
	"SECRET_IN_COMMIT":                ExitValidation,
	"PLAN_LIMIT_PREVIEWS":             ExitValidation,
	"PRODUCTION_NEEDS_MAIN":           ExitValidation,
	"PUSH_BEHIND":                     ExitValidation,
	"MERGE_CONFLICT":                  ExitValidation,
	"AUTH_REQUIRED":                   ExitAuth,
	"TOKEN_EXPIRED":                   ExitAuth,
	"TOKEN_REVOKED":                   ExitAuth,
	"TOKEN_SCOPE":                     ExitAuth,
	"AGENT_CATEGORY":                  ExitAuth,
	"AGENT_PAUSED":                    ExitAuth,
	"TOKEN_INVALID":                   ExitAuth,
	"FORBIDDEN_ROLE":                  ExitAuth,
	"PLATFORM_UNAVAILABLE":            ExitUnavailable,
	"UPSTREAM_UNAVAILABLE":            ExitUnavailable,
	"NODE_DOWN":                       ExitUnavailable,
	"RESTORE_POINT_NOT_ARCHIVED":      ExitUnavailable,
	"BUILD_FAILED":                    ExitDeploy,
	"BUILD_TIMEOUT":                   ExitDeploy,
	"SECRET_IN_IMAGE":                 ExitDeploy,
	"FILE_CAPABILITY_IN_IMAGE":        ExitDeploy,
	"IMAGE_PULL_FAILED":               ExitDeploy,
	"HEALTH_CHECK_FAILED":             ExitDeploy,
	"CONTAINER_CRASHED":               ExitDeploy,
	"MIGRATE_FAILED":                  ExitDeploy,
	"PACKAGE_MALICIOUS":               ExitDeploy,
	"DEPLOY_CANCELLED":                ExitDeploy,
	"PLATFORM_DEPLOY_FAILED":          ExitUnavailable,
}

func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	var e *Error
	if !stderrors.As(err, &e) {
		return ExitError
	}
	if e.Exit != 0 {
		return e.Exit
	}
	if code, ok := exitByCode[e.Code]; ok {
		return code
	}
	return ExitError
}

type Printer struct {
	JSON     bool
	Quiet    bool
	Color    bool
	Out      io.Writer
	Err      io.Writer
	Version  string
	Update   *UpdateCheck
	Security *SecurityNotices
}

type SecurityNotices struct {
	mu   sync.Mutex
	seen []string
}

type UpdateCheck struct {
	Current string

	mu     sync.Mutex
	latest string
}

func Outdated(current, latest string) bool {
	return latest != "" && current != "" && current != "dev" && current != latest
}

func columnWidths(header []string, rows [][]string) []int {
	return slices.Collect(func(yield func(int) bool) {
		for i := range header {
			widest := slices.Max(slices.Collect(func(cell func(int) bool) {
				for _, r := range slices.Concat([][]string{header}, rows) {
					if i < len(r) && !cell(len(r[i])) {
						return
					}
				}
			}))
			if !yield(widest) {
				return
			}
		}
	})
}

func tableLine(widths []int, cells []string) string {
	parts := slices.Collect(func(yield func(string) bool) {
		for i, c := range cells {
			if i < len(cells)-1 && !yield(c+strings.Repeat(" ", widths[i]-len(c))) {
				return
			}
		}
	})
	return strings.TrimRight(strings.Join(slices.Concat(parts, cells[max(0, len(cells)-1):]), "  "), " ")
}

func (p Printer) paint(code, s string) string {
	if !p.Color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (p Printer) Bold(s string) string { return p.paint("1", s) }
func (p Printer) Dim(s string) string  { return p.paint("2", s) }
func (p Printer) Warn(s string) string { return p.paint("33", s) }
func (p Printer) Bad(s string) string  { return p.paint("31", s) }
func (p Printer) Good(s string) string { return p.paint("32", s) }

func SortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

func Seconds(ms int64) string {
	tenths := max((ms+50)/100, 1)
	return fmt.Sprintf("%d.%d s", tenths/10, tenths%10)
}

func envelope(version string, v map[string]any) map[string]any {
	return lo.Assign(map[string]any{"whisk_cli": version, "api": APIVersion}, v)
}

func withNotices(body map[string]any, update map[string]any, security []string) map[string]any {
	updated := lo.Ternary(update != nil, map[string]any{"cli_update": update}, nil)
	secured := lo.Ternary(security != nil, map[string]any{"security_notice": security}, nil)
	return lo.Assign(body, updated, secured)
}

func (p Printer) blockLines(e *Error) []string {
	lines := []string{p.paint("31", e.Code) + ": " + e.Message}
	url, _ := e.Details["url"].(string)
	return slices.Concat(lines, indented(e.Fix), indented(url))
}

func indented(text string) []string {
	if text == "" {
		return nil
	}
	return []string{"  " + text}
}

func printed(err error) *Error {
	var e *Error
	if !stderrors.As(err, &e) {
		return &Error{Code: "CLI_ERROR", Message: err.Error(), Fix: "Read the message; if it names a platform problem, retry with backoff."}
	}
	return e
}

func updateNotice(current, latest string) map[string]any {
	if !Outdated(current, latest) {
		return nil
	}
	return map[string]any{"current": current, "latest": latest, "fix": "Run whisk update, then retry anything that failed as an unknown command."}
}

func unheard(n *SecurityNotices, v string) bool { return n == nil || v == "" }

type lineForm struct {
	json   bool
	silent bool
}

func lineFormOf(json bool, text string) lineForm {
	return lineForm{json: json, silent: !json && text == ""}
}

func withNotice(seen []string, v string) []string {
	if slices.Contains(seen, v) {
		return seen
	}
	return slices.Concat(seen, []string{v})
}
