package marts

import (
	"strings"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/mapping"
)

// PatchQuery renames legacy field names and {{field:}} placeholders.
// Placeholders stay in place so a later resolve step can bind them.
func PatchQuery(query any, _ string, maps *mapping.Set) any {
	query = jsonx.Clone(query)
	query = patchLegacyFieldNames(query, maps)
	return patchFieldPlaceholders(query, maps)
}

func patchLegacyFieldNames(v any, maps *mapping.Set) any {
	switch t := v.(type) {
	case []any:
		if len(t) >= 3 && str(t[0]) == "field" {
			if name, ok := jsonx.String(t[2]); ok && !strings.HasPrefix(name, "{{field:") {
				if renamed, ok := maps.Fields[name]; ok {
					t[2] = renamed
				}
			}
		}
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = patchLegacyFieldNames(item, maps)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			out[k] = patchLegacyFieldNames(child, maps)
		}
		return out
	default:
		return v
	}
}

func patchFieldPlaceholders(v any, maps *mapping.Set) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			out[k] = patchFieldPlaceholders(child, maps)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			if s, ok := jsonx.String(item); ok && strings.HasPrefix(s, "{{field:") {
				out[i] = rewriteFieldPlaceholder(s, maps)
				continue
			}
			out[i] = patchFieldPlaceholders(item, maps)
		}
		return out
	default:
		return v
	}
}

func rewriteFieldPlaceholder(placeholder string, maps *mapping.Set) string {
	raw := strings.TrimSuffix(strings.TrimPrefix(placeholder, "{{field:"), "}}")
	source, field, ok := strings.Cut(raw, ".")
	if !ok {
		return placeholder
	}
	return "{{field:" + maps.Table(source) + "." + maps.Field(field, source) + "}}"
}

func str(v any) string {
	s, _ := jsonx.String(v)
	return s
}

func cloneMap(m map[string]any) map[string]any {
	out, _ := jsonx.Map(jsonx.Clone(m))
	if out == nil {
		return map[string]any{}
	}
	return out
}
