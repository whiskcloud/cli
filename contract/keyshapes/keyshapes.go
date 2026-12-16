package keyshapes

import (
	_ "embed"
	"encoding/json"
	"regexp"
)

type Shape struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
}

//go:embed shapes.json
var listed []byte

var Shapes = func() []Shape {
	var out []Shape
	if err := json.Unmarshal(listed, &out); err != nil {
		panic("keyshapes: shapes.json: " + err.Error())
	}
	return out
}()

func Mask(name string) string { return "[REDACTED:" + name + "]" }

func Template(name string) string { return "${keep}" + Mask(name) + "${after}" }

var compiled = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(Shapes))
	for i, s := range Shapes {
		out[i] = regexp.MustCompile(s.Pattern)
	}
	return out
}()

func Text(v string) string {
	out, _ := Count(v)
	return out
}

func Count(v string) (string, int) {
	return countFrom(v, 0, 0)
}

func countFrom(v string, i, n int) (string, int) {
	if i >= len(compiled) {
		return v, n
	}
	found := len(compiled[i].FindAllStringIndex(v, -1))
	return countFrom(compiled[i].ReplaceAllString(v, Template(Shapes[i].Name)), i+1, n+found)
}

func Is(name, v string) bool {
	for i, s := range Shapes {
		if s.Name == name {
			return compiled[i].MatchString(v)
		}
	}
	return false
}
