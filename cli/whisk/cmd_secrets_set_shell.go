//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"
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
	out := make([]secretValue, 0, len(names))
	for _, name := range names {
		fmt.Fprint(s.env.Stderr, promptLine(name))
		raw, err := s.env.ReadHidden()
		fmt.Fprintln(s.env.Stderr)
		v, bad := promptedValue(name, raw, err)
		if bad != nil {
			return nil, bad
		}
		out = append(out, v)
	}
	return out, nil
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
