//purity:shell

package manifest

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/connect"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/redirects"
)

func Parse(src []byte) (Manifest, error) {
	var raw any
	if err := yaml.Unmarshal(src, &raw); err != nil {
		return Manifest{}, refused("does not parse as YAML: " + err.Error())
	}
	obj, ps := versioned(raw)
	if ps != nil {
		return Manifest{}, ps
	}
	dated := withFlagDays(obj)
	if invalid := validateSchema(dated); invalid != nil {
		return Manifest{}, invalid
	}
	decoded, err := decode(withRawDefaults(dated))
	if err != nil {
		return Manifest{}, refused(err.Error())
	}
	m := withDefaults(decoded)
	if broken := checkRules(m, lookUp(m)); broken != nil {
		return Manifest{}, broken
	}
	return m, nil
}

func validateSchema(obj map[string]any) Problems {
	err := compiledSchema.Validate(obj)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	ok := errors.As(err, &ve)
	if !ok {
		return refused(err.Error())
	}
	return flatten(ve, obj)
}

func flatten(ve *jsonschema.ValidationError, obj map[string]any) Problems {
	found := leaves(ve)
	return problemsIn(found, over.Map(found, saidOf), obj)
}

func saidOf(e *jsonschema.ValidationError) string {
	printer := message.NewPrinter(language.English)
	return e.ErrorKind.LocalizedString(printer)
}

func decode(obj map[string]any) (Manifest, error) {
	b, err := json.Marshal(withoutIgnored(obj))
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	source := bytes.NewReader(b)
	dec := json.NewDecoder(source)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func lookUp(m Manifest) lookedUp {
	return lookedUp{unknownZones: unknownZones(m.Functions), connections: checkedConnections(m.Connections), redirects: redirects.Check(m.Redirects)}
}

func checkedConnections(connections map[string]connect.Connection) map[string]checkedConnection {
	return over.Table(sortedConnections(connections), func(name string) (string, checkedConnection) {
		found, secrets := connect.Check(connections[name])
		return name, checkedConnection{found, secrets}
	})
}

func ConnectionSecrets(m Manifest) []string {
	return secretsIn(over.Map(sortedConnections(m.Connections), func(name string) []string { return connect.Secrets(m.Connections[name]) }))
}

func SetAlwaysOn(src []byte, on bool) ([]byte, error) {
	if _, err := Parse(src); err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	out, failed := alwaysOnEdit(src, doc, on)
	if failed != nil {
		return nil, failed
	}
	if out == nil {
		return src, nil
	}
	m, unread := Parse(out)
	if unread != nil {
		return nil, unread
	}
	return keptAlwaysOn(out, m.AlwaysOn, on)
}

var compiledSchema = mustCompile("whisk.schema.json", contract.ManifestSchema)

func Schema() *jsonschema.Schema { return compiledSchema }

func mustCompile(name string, src []byte) *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(src))
	if err != nil {
		panic(name + ": " + err.Error())
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(name, doc); err != nil {
		panic(name + ": " + err.Error())
	}
	return c.MustCompile(name)
}
