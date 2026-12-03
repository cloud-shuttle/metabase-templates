package marts

import (
	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/mapping"
)

// PatchVisualization renames legacy column names inside chart settings.
func PatchVisualization(vs any, _ any, maps *mapping.Set) any {
	if maps == nil {
		return vs
	}
	if s, ok := jsonx.String(vs); ok {
		parsed, err := jsonx.Unmarshal([]byte(s))
		if err != nil {
			return vs
		}
		vs = parsed
	}
	return renameStrings(vs, maps.Fields)
}

func renameStrings(v any, renames map[string]string) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			key := k
			if next, ok := renames[k]; ok {
				key = next
			}
			out[key] = renameStrings(child, renames)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = renameStrings(item, renames)
		}
		return out
	case string:
		if next, ok := renames[t]; ok {
			return next
		}
		return t
	default:
		return v
	}
}
