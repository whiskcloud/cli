//purity:shell

package main

import (
	"fmt"
	"go/format"
	"os"
	"path/filepath"

	"github.com/whisk-run/cli/templates/source"
)

func render(name string, part []entry) ([]byte, error) {
	src := []byte(generated(name, part))
	return format.Source(src)
}

func main() {
	root := rootFrom(os.Args)
	out := map[string][]byte{}
	for _, name := range []string{"typescript", "python", "go", "next", "astro"} {
		set, err := source.Read(filepath.Join(root, name))
		if err != nil {
			fail(err)
		}
		for i, part := range parts(entriesOf(set), partBudget) {
			src, renderErr := render(name, part)
			if renderErr != nil {
				fail(fmt.Errorf("generated source does not format: %w", renderErr))
			}
			out[fmt.Sprintf("files_%s_%d_gen.go", name, i+1)] = src
		}
	}
	old, err := filepath.Glob("files_*_gen.go")
	if err != nil {
		fail(err)
	}
	for _, f := range old {
		if _, ok := out[f]; !ok {
			if err := os.Remove(f); err != nil {
				fail(err)
			}
		}
	}
	for f, src := range out {
		if err := os.WriteFile(f, src, 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
