package template

import (
	"strings"

	"metabase-templates/internal/jsonx"
)

// RewriteDashboardLinks replaces a click-behavior dashboard id with {{dashboard:Name}}
// and a question id with {{card:ID}}. nameOf returns the dashboard name for an id.
// An unknown dashboard id is left unchanged. Question ids are always rewritten.
func RewriteDashboardLinks(v any, nameOf func(int) string) any {
	return walkLinks(v, func(cb map[string]any) {
		id, ok := jsonx.Int(cb["targetId"])
		if !ok {
			return
		}
		switch str(cb["linkType"]) {
		case "dashboard":
			if nameOf == nil {
				return
			}
			name := nameOf(id)
			if name == "" {
				return
			}
			cb["targetId"] = "{{dashboard:" + name + "}}"
		case "question":
			cb["targetId"] = "{{card:" + itoa(id) + "}}"
		}
	})
}

// BindQuestionLinks replaces {{card:ID}} in a question click-behavior with the live card id.
func BindQuestionLinks(v any, ids map[int]int) any {
	return walkLinks(v, func(cb map[string]any) {
		if str(cb["linkType"]) != "question" || ids == nil {
			return
		}
		raw, ok := jsonx.String(cb["targetId"])
		if !ok {
			return
		}
		id, ok := cardPlaceholder(raw)
		if !ok {
			return
		}
		if live, ok := ids[id]; ok {
			cb["targetId"] = live
		}
	})
}

// BindDashboardLinks replaces {{dashboard:Name}} with the id idOf returns.
// A name that does not exist yet is left as the placeholder and reported by the caller.
func BindDashboardLinks(v any, idOf func(string) (int, bool)) any {
	return walkLinks(v, func(cb map[string]any) {
		raw, ok := jsonx.String(cb["targetId"])
		if !ok || !strings.HasPrefix(raw, "{{dashboard:") || !strings.HasSuffix(raw, "}}") || idOf == nil {
			return
		}
		name := strings.TrimSuffix(strings.TrimPrefix(raw, "{{dashboard:"), "}}")
		if id, ok := idOf(name); ok {
			cb["targetId"] = id
		}
	})
}

func walkLinks(v any, edit func(map[string]any)) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, child := range t {
			if k == "click_behavior" {
				if cb, ok := jsonx.Map(child); ok {
					next := map[string]any{}
					for ck, cv := range cb {
						next[ck] = walkLinks(cv, edit)
					}
					edit(next)
					out[k] = next
					continue
				}
			}
			out[k] = walkLinks(child, edit)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, child := range t {
			out[i] = walkLinks(child, edit)
		}
		return out
	default:
		return v
	}
}

// CollectionName uses the flag when it is set, otherwise the collection recorded
// on the template by init or by hand.
func CollectionName(flag string, dash map[string]any) string {
	if strings.TrimSpace(flag) != "" {
		return flag
	}
	return str(dash["collection"])
}
