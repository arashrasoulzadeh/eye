package service

import (
	"testing"
	"encoding/json"
)

func TestMatchesPrimitiveType(t *testing.T) {
	cases := []struct {
		value    any
		typ      string
		expected bool
	}{
		{"hello", "string", true},
		{"hello", "number", false},
		{float64(42), "number", true},
		{float64(42), "integer", true},
		{json.Number("9007199254740993"), "number", true},
		{json.Number("9007199254740993"), "integer", true},
		{json.Number("9007199254740993"), "string", false},
		{float64(42), "string", false},
		{true, "boolean", true},
		{true, "string", false},
		{[]any{1, 2}, "array", true},
		{[]any{1, 2}, "string", false},
		{map[string]any{"a": 1}, "object", true},
		{map[string]any{"a": 1}, "string", false},
		{nil, "string", false},
		{nil, "number", false},
		{customType{}, "unknown", true},
	}

	for _, tc := range cases {
		got := matchesPrimitiveType(tc.value, tc.typ)
		if got != tc.expected {
			t.Errorf("matchesPrimitiveType(%v, %q) = %v, want %v", tc.value, tc.typ, got, tc.expected)
		}
	}
}

type customType struct{}

func TestGoType(t *testing.T) {
	cases := []struct {
		value    any
		expected string
	}{
		{"hello", "string"},
		{float64(42), "number"},
		{json.Number("9007199254740993"), "number"},
		{true, "boolean"},
		{[]any{1, 2}, "array"},
		{map[string]any{"a": 1}, "object"},
		{nil, "null"},
		{customType{}, "unknown"},
	}

	for _, tc := range cases {
		got := goType(tc.value)
		if got != tc.expected {
			t.Errorf("goType(%v) = %q, want %q", tc.value, got, tc.expected)
		}
	}
}

func TestFieldPath(t *testing.T) {
	cases := []struct {
		path     string
		expected string
	}{
		{"", ""},
		{"a", "a: "},
		{"a.b", "a.b: "},
		{"a.b.c", "a.b.c: "},
	}

	for _, tc := range cases {
		got := fieldPath(tc.path)
		if got != tc.expected {
			t.Errorf("fieldPath(%q) = %q, want %q", tc.path, got, tc.expected)
		}
	}
}

func TestJoinPath(t *testing.T) {
	cases := []struct {
		path, key, expected string
	}{
		{"", "a", "a"},
		{"a", "b", "a.b"},
		{"a.b", "c", "a.b.c"},
		{"", "", ""},
	}

	for _, tc := range cases {
		got := joinPath(tc.path, tc.key)
		if got != tc.expected {
			t.Errorf("joinPath(%q, %q) = %q, want %q", tc.path, tc.key, got, tc.expected)
		}
	}
}

func TestVersionedSchemaSubset(t *testing.T) {
	for _,tc:=range []struct{name,definition string; payload map[string]any; valid bool}{
		{"integer","{\"type\":\"object\",\"properties\":{\"n\":{\"type\":\"integer\"}}}",map[string]any{"n":float64(2)},true},
		{"fraction","{\"properties\":{\"n\":{\"type\":\"integer\"}}}",map[string]any{"n":float64(2.5)},false},
		{"large integer","{\"properties\":{\"n\":{\"type\":\"integer\"}}}",map[string]any{"n":json.Number("9007199254740993")},true},
		{"fraction literal","{\"properties\":{\"n\":{\"type\":\"integer\"}}}",map[string]any{"n":json.Number("9007199254740993.5")},false},
		{"required without type","{\"required\":[\"x\"]}",map[string]any{},false},
		{"null type","{\"properties\":{\"x\":{\"type\":\"null\"}}}",map[string]any{"x":nil},true},
		{"non-null","{\"properties\":{\"x\":{\"type\":\"null\"}}}",map[string]any{"x":"x"},false},
		{"null definition","null",map[string]any{},false},
		{"unknown type","{\"type\":\"unknown\"}",map[string]any{},false},
		{"unsupported keyword","{\"type\":\"object\",\"additionalProperties\":false}",map[string]any{},false},
		{"nested","{\"properties\":{\"x\":{\"required\":[\"y\"]}}}",map[string]any{"x":map[string]any{}},false},
	}{
		t.Run(tc.name,func(t *testing.T){
			errs,err:=validateVersionedPayload(tc.payload,tc.definition)
			if valid:=err==nil&&len(errs)==0;valid!=tc.valid{t.Fatalf("valid=%v errors=%v err=%v",valid,errs,err)}
		})
	}
	// The legacy validator retains its documented permissive behavior.
	if !matchesPrimitiveType(float64(2.5),"integer"){t.Fatal("legacy behavior changed")}
}

func TestVersionedSchemaRejectsAmbiguousDefinitions(t *testing.T) {
	for _, definition := range []string{
		`{"type":"object","type":"object"}`,
		`{"required":["x"],"required":[]}`,
		`{"properties":{"x":{"type":"number"},"x":{"type":"string"}}}`,
		`{"properties":{"x":{"type":"number"},"\u0078":{"type":"string"}}}`,
		`{"properties":{"outer":{"properties":{"inner":{"type":"integer","type":"number"}}}}}`,
		`{"required":["x","x"]}`,
		`{"required":[null]}`,
		`{"type":null}`,
	} {
		t.Run(definition, func(t *testing.T) {
			if _, err := validateVersionedPayload(map[string]any{}, definition); err == nil {
				t.Fatal("strict schema must reject ambiguous or invalid definition")
			}
		})
	}
	// Distinct properties and an explicitly empty property name are legal.
	definition := `{"type":"object","properties":{"":{"type":"string"},"x":{"type":"number"}},"required":["","x"]}`
	if errs, err := validateVersionedPayload(map[string]any{"":"ok","x":float64(1)}, definition); err != nil || len(errs) != 0 {
		t.Fatalf("valid definition rejected: %v %v", err, errs)
	}
}
