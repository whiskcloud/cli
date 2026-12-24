//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) secretValues(names []string, envFile string, fromStdin bool) ([]secretValue, error) {
	plan, bad := secretSource(names, envFile, fromStdin, s.env.ReadHidden != nil)
	if bad != nil {
		return nil, bad
	}
	if plan.File {
		return s.fileSecretValues(names, envFile)
	}
	if plan.Prompt {
		return s.promptSecretValues(names)
	}
	return s.stdinSecretValues(names[0])
}

func (s *session) fileSecretValues(names []string, envFile string) ([]secretValue, error) {
	raw, err := s.readEnvFile(envFile)
	if err != nil {
		return nil, err
	}
	values, err := parseEnvFile(raw)
	if err != nil {
		return nil, err
	}
	return pickSecretValues(values, names)
}

func (s *session) promptSecretValues(names []string) ([]secretValue, error) {
	return s.promptFrom(names, make([]secretValue, 0, len(names)))
}

func (s *session) promptFrom(names []string, out []secretValue) ([]secretValue, error) {
	asked := len(out) == len(names)
	if asked {
		return out, nil
	}
	name := names[len(out)]
	fmt.Fprint(s.env.Stderr, promptLine(name))
	raw, err := s.env.ReadHidden()
	fmt.Fprintln(s.env.Stderr)
	v, bad := promptedValue(name, raw, err)
	if bad != nil {
		return nil, bad
	}
	return s.promptFrom(names, slices.Concat(out, []secretValue{v}))
}
func (s *session) stdinSecretValues(name string) ([]secretValue, error) {
	raw, err := io.ReadAll(io.LimitReader(s.env.Stdin, 1<<20))
	values, bad := stdinSecret(name, raw, err)
	if bad != nil {
		return nil, bad
	}
	return values, nil
}

func (s *session) readEnvFile(path string) ([]byte, error) {
	fromStdin := envFileIsStdin(path)
	if fromStdin {
		raw, err := io.ReadAll(io.LimitReader(s.env.Stdin, 4<<20))
		if err != nil {
			return nil, envFileStdinError(err)
		}
		return raw, nil
	}
	full := envFilePath(s.env.Dir, path)
	raw, err := os.ReadFile(full)
	if err != nil {
		return nil, envFileReadError(full, err)
	}
	return raw, nil
}

func secretsSetCmd(s *session) *cobra.Command {
	set := secretsSetCommand(func(cmd *cobra.Command, args []string) error {
		org, app, err := s.secretScope(flagText(cmd, "scope"))
		if err != nil {
			return err
		}
		asked := cmd.Flags().Changed("previews")
		if asked {
			s.printer.Result(map[string]any{"org": org, "app": app, "names": args, "previews": true}, func(w io.Writer) {
				s.printBlocks(w, []reportBlock{{Text: "Nothing to change: previews receive what production does."}})
			})
			return nil
		}
		stdin, _ := cmd.Flags().GetBool("stdin")
		values, err := s.secretValues(args, flagText(cmd, "from-env"), stdin)
		if err != nil {
			return err
		}
		client, _, err := s.client()
		if err != nil {
			return err
		}
		done, err := s.setSecretValues(client, org, app, flagText(cmd, "note"), values)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "secrets": done}, func(w io.Writer) { s.printBlocks(w, secretSetBlocks(done)) })
		return nil
	})
	set.Flags().Bool("previews", false, "no longer does anything: previews receive what production does")
	_ = set.Flags().MarkDeprecated("previews", "previews receive what production does, so there is nothing to share")
	set.Flags().String("note", "", "a note kept with the new version, such as where the value came from")
	set.Flags().String("from-env", "", "a dotenv file of NAME=VALUE lines to set, or - for stdin")
	set.Flags().Bool("stdin", false, "read the value from stdin even on a terminal, instead of prompting")
	return set
}

func (s *session) setSecretValues(client *api.Client, org, app, note string, values []secretValue) ([]api.Secret, error) {
	return s.setSecretsFrom(client, org, app, note, values, make([]api.Secret, 0, len(values)))
}

func (s *session) setSecretsFrom(client *api.Client, org, app, note string, values []secretValue, done []api.Secret) ([]api.Secret, error) {
	finished := len(done) == len(values)
	if finished {
		return done, nil
	}
	v := values[len(done)]
	sec, err := api.Send(s.ctx, client, endpoints.SetSecretValue, apitypes.SecretValueRequest{Value: v.Value, AppID: app, Note: note}, org, v.Name)
	if err != nil {
		s.reportSetBefore(done)
		return nil, err
	}
	return s.setSecretsFrom(client, org, app, note, values, slices.Concat(done, []api.Secret{sec}))
}
func (s *session) reportSetBefore(done []api.Secret) {
	for _, line := range setBefore(done) {
		s.printer.Progress("%s", line)
	}
}
