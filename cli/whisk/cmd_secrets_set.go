package whisk

import (
	"bufio"
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

type secretValue struct {
	Name, Value string
}

func allAnswered(names []string, values []secretValue) bool { return len(values) == len(names) }

func allSet(values []secretValue, done []api.Secret) bool { return len(done) == len(values) }

func secretsSetCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "set NAME [NAME...] [--from-env FILE] [--note TEXT]",
		Short: "Set secret values, read from a hidden prompt, stdin or a dotenv file",
		Long: `Stores a new version of each secret, declaring the name first when it has none. Apps that read
it restart and take the new value; a deploy waiting on it goes ahead.

The value never goes on the command line. On a terminal it is typed at a prompt that does not
echo. Otherwise it is read from stdin, so pipe it in from wherever it is kept:

  op read op://vault/stripe/key | whisk secrets set STRIPE_SECRET_KEY

One trailing newline is dropped. With --from-env every NAME=VALUE line of a dotenv file (- for
stdin) is set; names given as well limit it to those. The CLI never prints a value: the answer
names each secret and its new version. Previews receive what production does.`,
		RunE: run,
	}
}

func secretNames(all []api.Secret) []string {
	return lo.Map(all, func(sec api.Secret, _ int) string { return sec.Name })
}

func setBefore(done []api.Secret) []string {
	if len(done) == 0 {
		return nil
	}
	return []string{"Set before the failure: " + strings.Join(secretNames(done), ", ")}
}

func secretSetBlocks(done []api.Secret) []reportBlock {
	return lo.Map(done, func(sec api.Secret, _ int) reportBlock {
		return reportBlock{Text: fmt.Sprintf("Set %s (%s scope) to version %d; apps that read it restart.", sec.Name, sec.Scope, sec.Version)}
	})
}

type secretPlan struct{ File, Prompt bool }

func secretSource(names []string, envFile string, fromStdin, canPrompt bool) (secretPlan, *output.Error) {
	switch {
	case envFile != "":
		return secretPlan{File: true}, nil
	case len(names) == 0:
		return secretPlan{}, output.New("INVALID_REQUEST", "No secret named.", "Pass the name: whisk secrets set NAME, with the value on stdin or typed at the prompt, or pass --from-env FILE.", nil)
	case canPrompt && !fromStdin:
		return secretPlan{Prompt: true}, nil
	case len(names) > 1:
		return secretPlan{}, output.New("INVALID_REQUEST", "Stdin holds one value, and several names were given.",
			"Set one name at a time with its value on stdin, or put NAME=VALUE lines in a file and pass --from-env FILE (or --from-env - for stdin).", map[string]any{"names": names})
	}
	return secretPlan{}, nil
}

func promptLine(name string) string { return "Value for " + name + " (not shown): " }

func promptedValue(name string, raw []byte, err error) (secretValue, *output.Error) {
	switch {
	case err != nil:
		return secretValue{}, output.New("CLI_ERROR", "The value could not be read: "+err.Error(), "Type the value at the prompt, or pipe it in on stdin.", nil)
	case len(raw) == 0:
		return secretValue{}, emptyValue(name)
	}
	return secretValue{Name: name, Value: string(raw)}, nil
}

func stdinSecret(name string, raw []byte, err error) ([]secretValue, *output.Error) {
	if err != nil {
		return nil, output.New("CLI_ERROR", "Stdin could not be read: "+err.Error(), "Pipe the value in on stdin.", nil)
	}
	value := stdinValue(raw)
	if value == "" {
		return nil, emptyValue(name)
	}
	return []secretValue{{Name: name, Value: value}}, nil
}

func emptyValue(name string) *output.Error {
	return output.New("INVALID_REQUEST", "No value came for "+name+".",
		"Pipe the value in on stdin (for example: printenv "+name+" | whisk secrets set "+name+"), or type it at the prompt on a terminal.", map[string]any{"name": name})
}

func envFileIsStdin(path string) bool { return path == "-" }

func envFilePath(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

func envFileStdinError(err error) *output.Error {
	return output.New("CLI_ERROR", "Stdin could not be read: "+err.Error(), "Pipe NAME=VALUE lines in on stdin.", nil)
}

func envFileReadError(path string, err error) *output.Error {
	return output.New("INVALID_REQUEST", "The file could not be read: "+err.Error(), "Pass the path of a file of NAME=VALUE lines, relative to the working directory, or - for stdin.", map[string]any{"file": path})
}

func stdinValue(raw []byte) string {
	return string(bytes.TrimSuffix(bytes.TrimSuffix(raw, []byte("\n")), []byte("\r")))
}

const envLineLimit = 1 << 20

type envLine struct {
	Value secretValue
	Skip  bool
	Bad   bool
}

func parseEnvLine(text string) envLine {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return envLine{Skip: true}
	}
	name, value, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(trimmed, "export ")), "=")
	if !ok || strings.TrimSpace(name) == "" {
		return envLine{Bad: true}
	}
	return envLine{Value: secretValue{Name: strings.TrimSpace(name), Value: unquote(strings.TrimSpace(value))}}
}

func parseEnvFile(raw []byte) ([]secretValue, error) {
	texts := strings.Split(string(raw), "\n")
	tooLong := slices.IndexFunc(texts, func(line string) bool { return len(line) >= envLineLimit })
	lines := lo.Map(texts[:lo.Ternary(tooLong < 0, len(texts), tooLong)], func(line string, _ int) envLine { return parseEnvLine(line) })
	if bad := slices.IndexFunc(lines, func(l envLine) bool { return l.Bad }); bad >= 0 {
		return nil, output.New("INVALID_REQUEST", fmt.Sprintf("Line %d is not NAME=VALUE.", bad+1), "Write one NAME=VALUE per line; lines starting with # are comments.", map[string]any{"line": bad + 1})
	}
	if tooLong >= 0 {
		return nil, output.New("INVALID_REQUEST", "The file could not be read: "+bufio.ErrTooLong.Error(), "Keep each line under 1 MB.", nil)
	}
	entries := lo.FilterMap(lines, func(l envLine, _ int) (secretValue, bool) { return l.Value, !l.Skip })
	if len(entries) == 0 {
		return nil, output.New("INVALID_REQUEST", "The file has no NAME=VALUE lines.", "Write one NAME=VALUE per line.", nil)
	}
	return latestValues(entries), nil
}

func latestValues(entries []secretValue) []secretValue {
	latest := valuesByName(entries)
	names := lo.Uniq(lo.Map(entries, func(v secretValue, _ int) string { return v.Name }))
	return lo.Map(names, func(name string, _ int) secretValue { return secretValue{Name: name, Value: latest[name]} })
}

func valuesByName(values []secretValue) map[string]string {
	return lo.SliceToMap(values, func(v secretValue) (string, string) { return v.Name, v.Value })
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func pickSecretValues(values []secretValue, names []string) ([]secretValue, error) {
	picked, err := namedValues(values, names)
	if err != nil {
		return nil, err
	}
	empty := lo.FilterMap(picked, func(v secretValue, _ int) (string, bool) { return v.Name, v.Value == "" })
	if len(empty) > 0 {
		return nil, output.New("INVALID_REQUEST", strings.Join(empty, ", ")+" has no value in the file.", "Give each name its value, or leave it out.", map[string]any{"names": empty})
	}
	return picked, nil
}

func namedValues(values []secretValue, names []string) ([]secretValue, error) {
	if len(names) == 0 {
		return values, nil
	}
	byName := valuesByName(values)
	missing := lo.Filter(names, func(name string, _ int) bool {
		_, ok := byName[name]
		return !ok
	})
	if len(missing) > 0 {
		return nil, output.New("INVALID_REQUEST", "The file has no line for "+strings.Join(missing, ", ")+".", "Add NAME=VALUE lines for them, or leave the names out to set every line.", map[string]any{"names": missing})
	}
	return lo.Map(names, func(name string, _ int) secretValue { return secretValue{Name: name, Value: byName[name]} }), nil
}
