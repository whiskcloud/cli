package whisk

import (
	"errors"
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/output"
)

func TestStdinValue(t *testing.T) {
	cases := []struct{ in, want string }{
		{"abc\n", "abc"},
		{"abc\r\n", "abc"},
		{"abc", "abc"},
		{"abc\n\n", "abc\n"},
		{"", ""},
		{"\n", ""},
		{" spaced \n", " spaced "},
	}
	for _, c := range cases {
		if got := stdinValue([]byte(c.in)); got != c.want {
			t.Errorf("stdinValue(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestParseEnvFile(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []secretValue
		err  bool
	}{
		{"plain lines", "A=1\nB=2\n", []secretValue{{"A", "1"}, {"B", "2"}}, false},
		{"comments, blanks and export", "# a comment\n\nexport A=1\n  B = two  \n", []secretValue{{"A", "1"}, {"B", "two"}}, false},
		{"quotes come off once", "A=\"x y\"\nB='z'\nC=\"'q'\"\nD=\"half\n", []secretValue{{"A", "x y"}, {"B", "z"}, {"C", "'q'"}, {"D", "\"half"}}, false},
		{"an equals sign in the value stays", "A=b=c\n", []secretValue{{"A", "b=c"}}, false},
		{"a name twice keeps the last value in the first place", "A=1\nB=2\nA=3\n", []secretValue{{"A", "3"}, {"B", "2"}}, false},
		{"crlf line ends", "A=1\r\nB=2\r\n", []secretValue{{"A", "1"}, {"B", "2"}}, false},
		{"a line without equals", "A=1\nnope\n", nil, true},
		{"a line without a name", "=1\n", nil, true},
		{"nothing to set", "# only a comment\n", nil, true},
	}
	for _, c := range cases {
		got, err := parseEnvFile([]byte(c.in))
		if (err != nil) != c.err {
			t.Errorf("%s: err %v", c.name, err)
			continue
		}
		if !c.err && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPickSecretValues(t *testing.T) {
	file := []secretValue{{"A", "1"}, {"B", "2"}, {"E", ""}}
	cases := []struct {
		name  string
		names []string
		want  []secretValue
		code  string
	}{
		{"names given, in their order", []string{"B", "A"}, []secretValue{{"B", "2"}, {"A", "1"}}, ""},
		{"a name the file lacks", []string{"A", "C"}, nil, "INVALID_REQUEST"},
		{"an empty value named", []string{"E"}, nil, "INVALID_REQUEST"},
		{"all lines, one of them empty", nil, nil, "INVALID_REQUEST"},
	}
	for _, c := range cases {
		got, err := pickSecretValues(file, c.names)
		var oe *output.Error
		if c.code != "" {
			if !errors.As(err, &oe) || oe.Code != c.code {
				t.Errorf("%s: err %v, want %s", c.name, err, c.code)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, got, err, c.want)
		}
	}
	if got, err := pickSecretValues(file[:2], nil); err != nil || len(got) != 2 {
		t.Errorf("every line: %v %v", got, err)
	}
}

func TestSecretSource(t *testing.T) {
	cases := []struct {
		name      string
		names     []string
		envFile   string
		fromStdin bool
		canPrompt bool
		want      secretPlan
		code      string
	}{
		{"a dotenv file", []string{"A"}, ".env", false, true, secretPlan{File: true}, ""},
		{"a dotenv file needs no name", nil, ".env", false, false, secretPlan{File: true}, ""},
		{"a dotenv file beats stdin", []string{"A"}, "-", true, true, secretPlan{File: true}, ""},
		{"no name", nil, "", false, true, secretPlan{}, "INVALID_REQUEST"},
		{"no name on stdin", nil, "", true, false, secretPlan{}, "INVALID_REQUEST"},
		{"a terminal prompts, one name", []string{"A"}, "", false, true, secretPlan{Prompt: true}, ""},
		{"a terminal prompts, several names", []string{"A", "B"}, "", false, true, secretPlan{Prompt: true}, ""},
		{"stdin overrides the prompt", []string{"A"}, "", true, true, secretPlan{}, ""},
		{"stdin with no terminal", []string{"A"}, "", false, false, secretPlan{}, ""},
		{"several names on stdin", []string{"A", "B"}, "", true, true, secretPlan{}, "INVALID_REQUEST"},
		{"several names with no terminal", []string{"A", "B"}, "", false, false, secretPlan{}, "INVALID_REQUEST"},
	}
	for _, c := range cases {
		got, err := secretSource(c.names, c.envFile, c.fromStdin, c.canPrompt)
		if got != c.want || (err == nil) != (c.code == "") || (err != nil && (err.Code != c.code || err.Fix == "")) {
			t.Errorf("%s: got %+v %v", c.name, got, err)
		}
	}
}

func TestPromptedValue(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		err  error
		want secretValue
		code string
	}{
		{"typed", "first-value-1234", nil, secretValue{"A_KEY", "first-value-1234"}, ""},
		{"kept as typed", " spaced \n", nil, secretValue{"A_KEY", " spaced \n"}, ""},
		{"nothing typed", "", nil, secretValue{}, "INVALID_REQUEST"},
		{"the terminal failed", "x", errors.New("closed"), secretValue{}, "CLI_ERROR"},
	}
	for _, c := range cases {
		got, err := promptedValue("A_KEY", []byte(c.raw), c.err)
		if got != c.want || (err == nil) != (c.code == "") || (err != nil && err.Code != c.code) {
			t.Errorf("%s: got %+v %v", c.name, got, err)
		}
	}
}

func TestPromptLineNamesNoValue(t *testing.T) {
	if got := promptLine("A_KEY"); got != "Value for A_KEY (not shown): " {
		t.Errorf("prompt = %q", got)
	}
}

func TestStdinSecret(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		err  error
		want []secretValue
		code string
	}{
		{"piped", "piped-value-1234\n", nil, []secretValue{{"A_KEY", "piped-value-1234"}}, ""},
		{"only a newline", "\n", nil, nil, "INVALID_REQUEST"},
		{"empty", "", nil, nil, "INVALID_REQUEST"},
		{"unreadable", "x", errors.New("closed"), nil, "CLI_ERROR"},
	}
	for _, c := range cases {
		got, err := stdinSecret("A_KEY", []byte(c.raw), c.err)
		if !reflect.DeepEqual(got, c.want) || (err == nil) != (c.code == "") || (err != nil && err.Code != c.code) {
			t.Errorf("%s: got %+v %v", c.name, got, err)
		}
	}
}

func TestEnvFilePath(t *testing.T) {
	for _, c := range []struct {
		dir, path, want string
		stdin           bool
	}{
		{"/work", "-", "/work/-", true},
		{"/work", ".env", "/work/.env", false},
		{"/work", "sub/.env", "/work/sub/.env", false},
		{"/work", "/etc/app.env", "/etc/app.env", false},
	} {
		if got := envFilePath(c.dir, c.path); got != c.want || envFileIsStdin(c.path) != c.stdin {
			t.Errorf("%q: got %q", c.path, got)
		}
	}
}
