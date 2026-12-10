package service

import (
	"bytes"
	"io"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sort"
	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

// jsonSchema is the minimal subset of JSON Schema this project's registered
// Schema.Definition documents actually use (see the admin UI's default
// template: {"type": "object", "properties": {...}, "required": [...]}).
// This is deliberately not a full JSON Schema implementation — just enough
// to catch the common evolution mistakes (missing required field, wrong
// primitive type) that "migration tooling" needs to flag.
type jsonSchema struct {
	Type       string                `json:"type"`
	Properties map[string]jsonSchema `json:"properties"`
	Required   []string              `json:"required"`
}

// ValidateEventAgainstSchema checks a decoded event payload (e.g. the
// "payload" field of an ingest event) against a registered schema version's
// Definition, returning a list of human-readable validation errors (empty
// means valid).
func ValidateEventAgainstSchema(payload map[string]any, schema *model.Schema) ([]string, error) {
	var def jsonSchema
	if err := json.Unmarshal([]byte(schema.Definition), &def); err != nil {
		return nil, fmt.Errorf("schema definition is not valid JSON: %w", err)
	}
	return validateAgainst(payload, def, ""), nil
}

func validateAgainst(value any, schema jsonSchema, path string) []string {
	var errs []string
	if schema.Type == "object" || (schema.Type == "" && schema.Properties != nil) {
		obj, ok := value.(map[string]any)
		if !ok {
			return []string{fieldPath(path) + "expected object"}
		}
		for _, req := range schema.Required {
			if _, ok := obj[req]; !ok {
				errs = append(errs, fmt.Sprintf("%smissing required field %q", fieldPath(path), req))
			}
		}
		for key, propSchema := range schema.Properties {
			if v, ok := obj[key]; ok {
				errs = append(errs, validateAgainst(v, propSchema, joinPath(path, key))...)
			}
		}
		return errs
	}
	if schema.Type == "" {
		return nil
	}
	if !matchesPrimitiveType(value, schema.Type) {
		errs = append(errs, fmt.Sprintf("%sexpected type %q, got %s", fieldPath(path), schema.Type, goType(value)))
	}
	return errs
}

func matchesPrimitiveType(value any, t string) bool {
	switch t {
	case "string":
		_, ok := value.(string)
		return ok
	case "number", "integer":
		switch value.(type) {
		case float64, json.Number:
			return true
		default:
			return false
		}
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	default:
		// Unknown/unsupported type keyword: don't fail validation over it.
		return true
	}
}

func goType(value any) string {
	switch value.(type) {
	case string:
		return "string"
	case float64, json.Number:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	case nil:
		return "null"
	default:
		return "unknown"
	}
}

func fieldPath(path string) string {
	if path == "" {
		return ""
	}
	return path + ": "
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}


// validateVersionedAdmission is opt-in. Unlike legacy reject mode, missing,
// duplicate or unreadable versions are never treated as unrestricted events.
func validateVersionedAdmission(db *gorm.DB, tenantID, name string, event map[string]any, fields []string, detect bool) bool {
	version := 1
	if raw, exists := event["event_version"]; exists {
		n, ok := raw.(float64)
		if !ok || math.IsNaN(n) || n < 1 || n > math.MaxInt32 || math.Trunc(n) != n { return false }
		version = int(n)
	}
	var schemas []model.Schema
	if err := db.Where("tenant_id = ? AND name = ? AND version = ?", tenantID, name, version).Limit(2).Find(&schemas).Error; err != nil || len(schemas) != 1 { return false }
	payload, ok := event["payload"].(map[string]any)
	if !ok || payload == nil { return false }
	errs, err := ValidateVersionedEventAgainstSchema(payload, &schemas[0], fields, detect)
	return err == nil && len(errs) == 0
}


// Versioned admission fails closed for unsupported schema keywords rather than
// implying full JSON Schema support. Legacy validation remains permissive.
func validateVersionedPayload(payload map[string]any, definition string) ([]string, error) {
	def, err := parseVersionedSchema(json.RawMessage(definition))
	if err != nil { return nil, err }
	return validateVersionedValue(payload, def, ""), nil
}

// strictSchemaObject preserves the distinction between unique and repeated
// decoded member names, which unmarshalling directly into a map loses.
func strictSchemaObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("schema must be an object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("invalid schema member")
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("duplicate schema member")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[key] = value
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return nil, fmt.Errorf("invalid schema object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing schema data")
	}
	return fields, nil
}

func parseVersionedSchema(raw json.RawMessage) (jsonSchema, error) {
	var def jsonSchema
	fields, err := strictSchemaObject(raw)
	if err != nil {
		return def, err
	}
	for key, value := range fields {
		switch key {
		case "type":
			if err := json.Unmarshal(value, &def.Type); err != nil { return def, err }
			switch def.Type {
			case "object","array","string","number","integer","boolean","null":
			default: return def, fmt.Errorf("unsupported schema type")
			}
		case "properties":
			properties, err := strictSchemaObject(value)
			if err != nil {
				return def, fmt.Errorf("invalid properties object: %w", err)
			}
			def.Properties = make(map[string]jsonSchema, len(properties))
			for name, child := range properties {
				parsed, err := parseVersionedSchema(child)
				if err != nil { return def, err }
				def.Properties[name] = parsed
			}
		case "required":
			var required []*string
			if err := json.Unmarshal(value, &required); err != nil || required == nil {
				return def, fmt.Errorf("required must be an array of strings")
			}
			def.Required = make([]string, 0, len(required))
			seen := make(map[string]bool, len(required))
			for _, name := range required {
				if name == nil || seen[*name] {
					return def, fmt.Errorf("required names must be distinct strings")
				}
				seen[*name] = true
				def.Required = append(def.Required, *name)
			}
		default:
			return def, fmt.Errorf("unsupported schema keyword")
		}
	}
	if def.Type != "" && def.Type != "object" && (def.Properties != nil || def.Required != nil) {
		return def, fmt.Errorf("object keywords require an object schema")
	}
	return def, nil
}

func validateVersionedValue(value any, def jsonSchema, path string) []string {
	if def.Type == "object" || def.Properties != nil || def.Required != nil {
		obj, ok := value.(map[string]any)
		if !ok || obj == nil { return []string{fieldPath(path)+"expected object"} }
		var errs []string
		for _, required := range def.Required {
			if _, exists := obj[required]; !exists { errs = append(errs, fieldPath(joinPath(path,required))+"required field missing") }
		}
		keys := make([]string,0,len(def.Properties))
		for key := range def.Properties { keys = append(keys,key) }
		sort.Strings(keys)
		for _, key := range keys {
			if item, exists := obj[key]; exists { errs = append(errs,validateVersionedValue(item,def.Properties[key],joinPath(path,key))...) }
		}
		return errs
	}
	if def.Type == "" { return nil }
	valid := matchesPrimitiveType(value, def.Type)
	switch def.Type {
	case "null":
		valid = value == nil
	case "integer":
		switch n := value.(type) {
		case float64:
			valid = !math.IsNaN(n) && !math.IsInf(n,0) && math.Trunc(n)==n
		case json.Number:
			// HTTP normalization preserves json.Number only for integer
			// literals; ordinary decimal/exponent numbers arrive as float64.
			valid = json.Valid([]byte(n.String())) && !strings.ContainsAny(n.String(),".eE") && len(n.String())>0 && (n.String()[0]=='-' || (n.String()[0]>='0' && n.String()[0]<='9'))
		default: valid = false
		}
	}
	if !valid { return []string{fieldPath(path)+"expected "+def.Type} }
	return nil
}

// ValidateVersionedEventAgainstSchema previews the same redacted payload
// constraints as versioned admission, without admission or persistence.
func ValidateVersionedEventAgainstSchema(payload map[string]any, schema *model.Schema, fields []string, detect bool) ([]string, error) {
	if payload == nil || schema == nil { return nil, fmt.Errorf("payload object and schema are required") }
	redacted, _ := ApplyPIIPolicy(payload, fields, detect).(map[string]any)
	return validateVersionedPayload(redacted, schema.Definition)
}
