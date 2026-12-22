package naughty

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

//go:embed blns.json
var raw []byte

var list = func() []string {
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		panic("naughty: blns.json is not a JSON list of strings: " + err.Error())
	}
	return out
}()

const sampleEvery = 25

func pick(full bool) []string {
	sampled := over.MapAt(list, func(i int, s string) []string {
		if full || i%sampleEvery == 0 {
			return []string{s}
		}
		return nil
	})
	return slices.Concat(slices.Concat(sampled...), Extra)
}

var Extra = []string{
	"",
	" ",
	"\x00",
	"a\x00b",
	"\r\n",
	"\xff\xfe",
	"\xc3\x28",
	"../../../../etc/passwd",
	"..\\..\\..\\windows\\win.ini",
	"%2e%2e%2f%2e%2e%2f",
	"/",
	"//",
	"~",
	"-",
	"--help",
	"$(id)",
	"`id`",
	"${HOME}",
	"{{.}}",
	"%s%s%s%n",
	"null",
	"undefined",
	"__proto__",
	"constructor",
	"admin",
	"api",
	"www",
	"xn--80ak6aa92e",
	"a.b.c.d.e.f.g",
	longString(70000),
}

func longString(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	return strings.Repeat(letters, n/len(letters)) + letters[:n%len(letters)]
}
