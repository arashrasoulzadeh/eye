package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// MaxSchemaCompatibilityBytes bounds each definition in the opt-in preview.
const MaxSchemaCompatibilityBytes = 64 << 10

// SchemaCompatibilityResult reports the first deterministic narrowing.
// Path is a JSON Pointer into the decoded payload, not the schema document.
type SchemaCompatibilityResult struct {
	Compatible bool   `json:"compatible"`
	Reason     string `json:"reason,omitempty"`
	Path       string `json:"path,omitempty"`
}

// CheckVersionedSchemaCompatibility checks whether every object payload
// accepted by the previous strict definition is accepted by the candidate.
// It compares constraints after redaction, not the redaction policy itself.
func CheckVersionedSchemaCompatibility(previous, candidate string) (SchemaCompatibilityResult, error) {
	if len(previous) > MaxSchemaCompatibilityBytes || len(candidate) > MaxSchemaCompatibilityBytes {
		return SchemaCompatibilityResult{}, fmt.Errorf("schema definition exceeds compatibility preview limit")
	}
	old, err := parseVersionedSchema(json.RawMessage(previous))
	if err != nil {
		return SchemaCompatibilityResult{}, fmt.Errorf("invalid previous strict definition")
	}
	next, err := parseVersionedSchema(json.RawMessage(candidate))
	if err != nil {
		return SchemaCompatibilityResult{}, fmt.Errorf("invalid candidate strict definition")
	}
	// Ingestion only accepts object payloads, even for an unconstrained root.
	for _, root := range []*jsonSchema{&old, &next} {
		if typ := compatibilityType(*root); typ != "" && typ != "object" {
			return SchemaCompatibilityResult{}, fmt.Errorf("compatibility preview requires object payload definitions")
		}
		root.Type = "object"
	}
	return compareSchemaConstraints(old, next, ""), nil
}

func compatibilityType(def jsonSchema) string {
	if def.Properties != nil || def.Required != nil {
		return "object"
	}
	return def.Type
}

func compatibilityPath(path, key string) string {
	return path + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func compareSchemaConstraints(old, next jsonSchema, path string) SchemaCompatibilityResult {
	ok := SchemaCompatibilityResult{Compatible: true}
	oldType, nextType := compatibilityType(old), compatibilityType(next)
	if nextType == "" {
		return ok
	}
	if oldType != nextType {
		if oldType == "integer" && nextType == "number" {
			return ok
		}
		return SchemaCompatibilityResult{Reason: "type_narrowed", Path: path}
	}
	if nextType != "object" {
		return ok
	}
	required := make(map[string]bool, len(old.Required))
	for _, name := range old.Required {
		required[name] = true
	}
	nextRequired := append([]string(nil), next.Required...)
	sort.Strings(nextRequired)
	for _, name := range nextRequired {
		if !required[name] {
			return SchemaCompatibilityResult{Reason: "required_added", Path: compatibilityPath(path, name)}
		}
	}
	keys := make([]string, 0, len(next.Properties))
	for name := range next.Properties {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, name := range keys {
		// Unknown properties were previously permitted with arbitrary values.
		result := compareSchemaConstraints(old.Properties[name], next.Properties[name], compatibilityPath(path, name))
		if !result.Compatible {
			return result
		}
	}
	return ok
}
