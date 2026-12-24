// Package schema validates Fleet Manager JSON documents.
package schema

import (
	"bytes"
	_ "embed"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Version is the schema version of Fleet Manager documents.
const Version = "0.3.0"

const schemaID = "https://example.invalid/fleet-manager/fleet-report.schema.json"

//go:embed fleet-report.schema.json
var reportSchema []byte

type validators struct {
	report        *jsonschema.Schema
	catalog       *jsonschema.Schema
	node          *jsonschema.Schema
	clusterResult *jsonschema.Schema
	result        *jsonschema.Schema
}

var compiledValidators = sync.OnceValues(compileValidators)

// ValidateReport validates data as a Fleet Manager report.
// Schema violations include the JSON Pointer to the failing value and the reason it is invalid.
func ValidateReport(data []byte) error {
	schemas, err := compiledValidators()
	if err != nil {
		return err
	}
	return validate(data, schemas.report)
}

// ValidateCatalog validates data as a Fleet Manager catalog.
// Schema violations include the JSON Pointer to the failing value and the reason it is invalid.
func ValidateCatalog(data []byte) error {
	schemas, err := compiledValidators()
	if err != nil {
		return err
	}
	return validate(data, schemas.catalog)
}

// ValidateNode validates data as one node of a catalog's tree, where a root or an area must be one the schema fixes.
// Schema violations include the JSON Pointer to the failing value and the reason it is invalid.
func ValidateNode(data []byte) error {
	schemas, err := compiledValidators()
	if err != nil {
		return err
	}
	return validate(data, schemas.node)
}

// ValidateClusterResult validates data as a single Fleet Manager cluster result.
// Schema violations include the JSON Pointer to the failing value and the reason it is invalid.
func ValidateClusterResult(data []byte) error {
	schemas, err := compiledValidators()
	if err != nil {
		return err
	}
	return validate(data, schemas.clusterResult)
}

// ValidateResult validates data as the result of one check, including any service entries.
// Schema violations include the JSON Pointer to the failing value and the reason it is invalid.
func ValidateResult(data []byte) error {
	schemas, err := compiledValidators()
	if err != nil {
		return err
	}
	return validate(data, schemas.result)
}

func compileValidators() (validators, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(reportSchema))
	if err != nil {
		return validators{}, fmt.Errorf("decode embedded Fleet Manager schema: %w", err)
	}

	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err := compiler.AddResource(schemaID, doc); err != nil {
		return validators{}, fmt.Errorf("register embedded Fleet Manager schema: %w", err)
	}
	report, err := compiler.Compile(schemaID)
	if err != nil {
		return validators{}, fmt.Errorf("compile Fleet Manager report schema: %w", err)
	}
	clusterResult, err := compiler.Compile(schemaID + "#/$defs/clusterResult")
	if err != nil {
		return validators{}, fmt.Errorf("compile Fleet Manager cluster result schema: %w", err)
	}
	catalog, err := compiler.Compile(schemaID + "#/$defs/catalog")
	if err != nil {
		return validators{}, fmt.Errorf("compile Fleet Manager catalog schema: %w", err)
	}
	node, err := compiler.Compile(schemaID + "#/$defs/node")
	if err != nil {
		return validators{}, fmt.Errorf("compile Fleet Manager catalog node schema: %w", err)
	}
	result, err := compiler.Compile(schemaID + "#/$defs/result")
	if err != nil {
		return validators{}, fmt.Errorf("compile Fleet Manager check result schema: %w", err)
	}
	return validators{report: report, catalog: catalog, node: node, clusterResult: clusterResult, result: result}, nil
}

func validate(data []byte, schema *jsonschema.Schema) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode Fleet Manager JSON: %w", err)
	}
	return schema.Validate(doc)
}
