package whisk

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func secretsSetCmd(s *session, scope *string) *cobra.Command {
	var previews bool
	var note, envFile string
	var fromStdin bool
	set := &cobra.Command{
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
		RunE: func(cmd *cobra.Command, args []string) error {
			org, app, err := s.secretScope(*scope)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("previews") {
				s.printer.Result(map[string]any{"org": org, "app": app, "names": args, "previews": true}, func(w io.Writer) {
					fmt.Fprintln(w, "Nothing to change: previews receive what production does.")
				})
				return nil
			}
			values, err := s.secretValues(args, envFile, fromStdin)
			if err != nil {
				return err
			}
			client, _, err := s.client()
			if err != nil {
				return err
			}
			done := make([]api.Secret, 0, len(values))
			for _, v := range values {
				sec, err := api.Send(s.ctx, client, endpoints.SetSecretValue, apitypes.SecretValueRequest{Value: v.Value, AppID: app, Note: note}, org, v.Name)
				if err != nil {
					if len(done) > 0 {
						s.printer.Progress("Set before the failure: %s", strings.Join(secretNames(done), ", "))
					}
					return wrap(err)
				}
				done = append(done, sec)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "secrets": done}, func(w io.Writer) {
				for _, sec := range done {
					fmt.Fprintf(w, "Set %s (%s scope) to version %d; apps that read it restart.\n", sec.Name, sec.Scope, sec.Version)
				}
			})
			return nil
		},
	}
	set.Flags().BoolVar(&previews, "previews", false, "no longer does anything: previews receive what production does")
	_ = set.Flags().MarkDeprecated("previews", "previews receive what production does, so there is nothing to share")
	set.Flags().StringVar(&note, "note", "", "a note kept with the new version, such as where the value came from")
	set.Flags().StringVar(&envFile, "from-env", "", "a dotenv file of NAME=VALUE lines to set, or - for stdin")
	set.Flags().BoolVar(&fromStdin, "stdin", false, "read the value from stdin even on a terminal, instead of prompting")
	return set
}

type secretValue struct {
	Name, Value string
}

func secretNames(all []api.Secret) []string {
	out := make([]string, len(all))
	for i, sec := range all {
		out[i] = sec.Name
	}
	return out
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
	raw = bytes.TrimSuffix(raw, []byte("\n"))
	raw = bytes.TrimSuffix(raw, []byte("\r"))
	return string(raw)
}

func parseEnvFile(raw []byte) ([]secretValue, error) {
	var out []secretValue
	at := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		name, value, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			return nil, output.New("INVALID_REQUEST", fmt.Sprintf("Line %d is not NAME=VALUE.", n), "Write one NAME=VALUE per line; lines starting with # are comments.", map[string]any{"line": n})
		}
		value = unquote(strings.TrimSpace(value))
		if i, seen := at[name]; seen {
			out[i].Value = value
			continue
		}
		at[name] = len(out)
		out = append(out, secretValue{Name: name, Value: value})
	}
	if err := sc.Err(); err != nil {
		return nil, output.New("INVALID_REQUEST", "The file could not be read: "+err.Error(), "Keep each line under 1 MB.", nil)
	}
	if len(out) == 0 {
		return nil, output.New("INVALID_REQUEST", "The file has no NAME=VALUE lines.", "Write one NAME=VALUE per line.", nil)
	}
	return out, nil
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func pickSecretValues(values []secretValue, names []string) ([]secretValue, error) {
	picked := values
	if len(names) > 0 {
		byName := map[string]string{}
		for _, v := range values {
			byName[v.Name] = v.Value
		}
		var missing []string
		picked = make([]secretValue, 0, len(names))
		for _, name := range names {
			value, ok := byName[name]
			if !ok {
				missing = append(missing, name)
				continue
			}
			picked = append(picked, secretValue{Name: name, Value: value})
		}
		if len(missing) > 0 {
			return nil, output.New("INVALID_REQUEST", "The file has no line for "+strings.Join(missing, ", ")+".", "Add NAME=VALUE lines for them, or leave the names out to set every line.", map[string]any{"names": missing})
		}
	}
	var empty []string
	for _, v := range picked {
		if v.Value == "" {
			empty = append(empty, v.Name)
		}
	}
	if len(empty) > 0 {
		return nil, output.New("INVALID_REQUEST", strings.Join(empty, ", ")+" has no value in the file.", "Give each name its value, or leave it out.", map[string]any{"names": empty})
	}
	return picked, nil
}
