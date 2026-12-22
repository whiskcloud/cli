//purity:shell

package doctor

import (
	"bytes"

	"github.com/moby/buildkit/frontend/dockerfile/parser"
)

func instructionLines(src []byte) []instruction {
	reader := bytes.NewReader(src)
	res, err := parser.Parse(reader)
	if err != nil {
		return nil
	}
	if res.AST == nil {
		return nil
	}
	return instructionsIn(res.AST)
}
