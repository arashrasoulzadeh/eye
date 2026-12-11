package service

import (
    "strings"
    "testing"
)

func TestVersionedSchemaCompatibility(t *testing.T) {
    for _, tc := range []struct {
        name, previous, candidate, reason, path string
    }{
        {"unconstrained roots", `{}`, `{"type":"object"}`, "", ""},
        {"remove constraint", `{"properties":{"x":{"type":"string"}}}`, `{}`, "", ""},
        {"widen integer", `{"properties":{"x":{"type":"integer"}}}`, `{"properties":{"x":{"type":"number"}}}`, "", ""},
        {"narrow number", `{"properties":{"x":{"type":"number"}}}`, `{"properties":{"x":{"type":"integer"}}}`, "type_narrowed", "/x"},
        {"new optional constraint", `{}`, `{"properties":{"x":{"type":"string"}}}`, "type_narrowed", "/x"},
        {"new unconstrained property", `{}`, `{"properties":{"x":{}}}`, "", ""},
        {"new required", `{"properties":{"x":{"type":"string"}}}`, `{"properties":{"x":{"type":"string"}},"required":["x"]}`, "required_added", "/x"},
        {"remove required", `{"required":["x"]}`, `{}`, "", ""},
        {"nested required", `{"properties":{"x":{"type":"object"}}}`, `{"properties":{"x":{"required":["a/b~"]}}}`, "required_added", "/x/a~1b~0"},
        {"nested inferred object", `{"properties":{"x":{"required":[]}}}`, `{"properties":{"x":{"type":"object"}}}`, "", ""},
        {"object to unrestricted", `{"properties":{"x":{"type":"object"}}}`, `{"properties":{"x":{}}}`, "", ""},
        {"null to string", `{"properties":{"x":{"type":"null"}}}`, `{"properties":{"x":{"type":"string"}}}`, "type_narrowed", "/x"},
        {"stable first path", `{}`, `{"properties":{"z":{"type":"array"},"a":{"type":"boolean"}}}`, "type_narrowed", "/a"},
        {"empty property", `{}`, `{"required":[""]}`, "required_added", "/"},
    } {
        t.Run(tc.name, func(t *testing.T) {
            got, err := CheckVersionedSchemaCompatibility(tc.previous, tc.candidate)
            if err != nil || got.Compatible != (tc.reason == "") || got.Reason != tc.reason || got.Path != tc.path {
                t.Fatalf("got %+v err=%v", got, err)
            }
        })
    }
}

func TestVersionedSchemaCompatibilityRejectsUnassessableDefinitions(t *testing.T) {
    for _, definition := range []string{
        `null`, `{"type":"array"}`, `{"additionalProperties":false}`,
        `{"type":"object","type":"object"}`, `{"required":["x","x"]}`,
        `{} {}`, strings.Repeat(" ", 65537) + "{}",
    } {
        if _, err := CheckVersionedSchemaCompatibility(definition, "{}"); err == nil {
            t.Fatal("unassessable previous definition accepted")
        }
        if _, err := CheckVersionedSchemaCompatibility("{}", definition); err == nil {
            t.Fatal("unassessable candidate definition accepted")
        }
    }
}
