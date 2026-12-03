// Package jsonx walks Metabase JSON without turning field ids into floats.
package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// Unmarshal decodes JSON with numbers preserved as json.Number.
func Unmarshal(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// Marshal encodes v after converting json.Number to int64 or float64.
func Marshal(v any) ([]byte, error) {
	return json.Marshal(normalize(v))
}

// MarshalIndent is Marshal with two-space indentation.
func MarshalIndent(v any) ([]byte, error) {
	return json.MarshalIndent(normalize(v), "", "  ")
}

// Clone deep-copies a JSON value.
func Clone(v any) any {
	b, err := Marshal(v)
	if err != nil {
		return v
	}
	out, err := Unmarshal(b)
	if err != nil {
		return v
	}
	return out
}

func normalize(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			out[k] = normalize(child)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, child := range t {
			out[i] = normalize(child)
		}
		return out
	default:
		return v
	}
}

// Map returns v as an object.
func Map(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

// Slice returns v as an array.
func Slice(v any) ([]any, bool) {
	s, ok := v.([]any)
	return s, ok
}

// String returns v as a string.
func String(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// Int returns v as an int when it is an integer JSON number.
func Int(v any) (int, bool) {
	switch t := v.(type) {
	case json.Number:
		i, err := t.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		if t == float64(int64(t)) {
			return int(t), true
		}
		return 0, false
	default:
		return 0, false
	}
}

// MustInt is Int that panics with context. Used only in tests via callers that check ok.
func FormatInt(v any) string {
	if i, ok := Int(v); ok {
		return strconv.Itoa(i)
	}
	return fmt.Sprint(v)
}
