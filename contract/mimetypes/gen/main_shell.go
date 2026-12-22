//purity:shell

package main

import (
	"encoding/json"
	"fmt"
	"go/format"
	"os"
)

func main() {
	wrong := misused(os.Args)
	if wrong {
		_, _ = os.Stderr.WriteString("usage: gen <db.json> <version> <out.go>\n")
		os.Exit(2)
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		_, _ = os.Stderr.WriteString(fmt.Sprintln(err))
		os.Exit(1)
	}
	var db map[string]entry
	if err := json.Unmarshal(raw, &db); err != nil {
		_, _ = os.Stderr.WriteString(fmt.Sprintln(err))
		os.Exit(1)
	}
	source := []byte(generate(db, os.Args[2]))
	out, err := format.Source(source)
	if err != nil {
		_, _ = os.Stderr.WriteString(fmt.Sprintln(err))
		os.Exit(1)
	}
	if err := os.WriteFile(os.Args[3], out, 0o644); err != nil {
		_, _ = os.Stderr.WriteString(fmt.Sprintln(err))
		os.Exit(1)
	}
}
