//purity:shell

package graph

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

func Parse(src []byte) (Graph, error) {
	var raw any
	if err := yaml.Unmarshal(src, &raw); err != nil {
		return Graph{}, Problems{{Path: "", Message: "does not parse as YAML: " + err.Error()}}
	}
	if raw == nil {
		return Graph{}, Problems{{Path: "", Message: "the file is empty"}}
	}
	if err := compiled.Validate(raw); err != nil {
		var ve *jsonschema.ValidationError
		if ok := errors.As(err, &ve); ok {
			return Graph{}, flatten(ve)
		}
		return Graph{}, Problems{{Path: "", Message: err.Error()}}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return Graph{}, Problems{{Path: "", Message: err.Error()}}
	}
	var decoded Graph
	if err := json.Unmarshal(b, &decoded); err != nil {
		return Graph{}, Problems{{Path: "", Message: err.Error()}}
	}
	g := Graph{Steps: withKinds(decoded.Steps)}
	if ps := rules(g); ps != nil {
		return Graph{}, ps
	}
	return g, nil
}

func flatten(ve *jsonschema.ValidationError) Problems {
	return byPath(over.Map(leaves(ve), func(e *jsonschema.ValidationError) Problem {
		printer := message.NewPrinter(language.English)
		return Problem{Path: "/" + strings.Join(e.InstanceLocation, "/"), Message: e.ErrorKind.LocalizedString(printer)}
	}))
}
