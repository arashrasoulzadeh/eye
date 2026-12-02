package eyesdk

import (
	"bytes"
	"encoding/json"
)

// snapshotReceiptMap normalizes to JSON's data model at enqueue time,
// retaining the exact number text rather than rounding large integers.
func snapshotReceiptMap(input map[string]any) (map[string]any, error) {
	if input == nil {
		return nil, nil
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var snapshot map[string]any
	if err := decoder.Decode(&snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// cloneReceiptMap copies the already-normalized JSON tree without calling
// user-defined marshalers or exposing mutable maps/slices in diagnostics.
func cloneReceiptMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	out := make(map[string]any, len(input))
	for k, v := range input {
		out[k] = cloneReceiptValue(v)
	}
	return out
}

func cloneReceiptValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return cloneReceiptMap(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = cloneReceiptValue(item)
		}
		return out
	default:
		return v
	}
}
