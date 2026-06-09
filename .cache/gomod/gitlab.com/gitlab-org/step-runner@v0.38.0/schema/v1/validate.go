package schema

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

// identPattern is the pattern for valid step, input, output, and env identifiers.
var identPattern = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// validateIdentifier returns an error if value does not match the identifier pattern.
func validateIdentifier(value, context string) error {
	if !identPattern.MatchString(value) {
		return fmt.Errorf("%s %q: invalid identifier", context, value)
	}
	return nil
}

var (
	//go:embed spec.json
	specSchemaString string
	//go:embed step.json
	stepSchemaString string

	specSchema *jsonschema.Schema
	stepSchema *jsonschema.Schema
)

func mustCompileString(url, schema string) *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(schema))
	if err != nil {
		panic(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(url, doc); err != nil {
		panic(err)
	}
	return c.MustCompile(url)
}

func init() {
	specSchema = mustCompileString("spec.json", specSchemaString)
	stepSchema = mustCompileString("step.json", stepSchemaString)
}

func validateSpec(spec Spec) error {
	untyped, err := untype(spec)
	if err != nil {
		return err
	}
	return specSchema.Validate(untyped)
}

func validateStep(step Step) error {
	untyped, err := untype(step)
	if err != nil {
		return err
	}
	return stepSchema.Validate(untyped)
}

func untype(v any) (any, error) {
	data, err := yaml.Marshal(v)
	if err != nil {
		return nil, err
	}
	var untyped any
	err = yaml.Unmarshal(data, &untyped)
	if err != nil {
		return nil, err
	}
	return untyped, nil
}
