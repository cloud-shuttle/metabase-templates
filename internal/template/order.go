package template

import "metabase-templates/internal/jsonx"

func collectSourceCards(v any, found map[int]struct{}) {
	switch t := v.(type) {
	case map[string]any:
		if id, ok := jsonx.Int(t["source-card"]); ok {
			found[id] = struct{}{}
		}
		for _, child := range t {
			collectSourceCards(child, found)
		}
	case []any:
		if len(t) >= 3 && str(t[0]) == "metric" {
			if id, ok := jsonx.Int(t[2]); ok {
				found[id] = struct{}{}
			}
			if placeholder, ok := jsonx.String(t[2]); ok {
				if id, ok := cardPlaceholder(placeholder); ok {
					found[id] = struct{}{}
				}
			}
		}
		for _, child := range t {
			collectSourceCards(child, found)
		}
	case string:
		if id, ok := cardPlaceholder(t); ok {
			found[id] = struct{}{}
		}
	}
}

func cardPlaceholder(s string) (int, bool) {
	const prefix = "{{card:"
	if len(s) < len(prefix)+2 || s[:len(prefix)] != prefix || s[len(s)-2:] != "}}" {
		return 0, false
	}
	var id int
	for _, r := range s[len(prefix) : len(s)-2] {
		if r < '0' || r > '9' {
			return 0, false
		}
		id = id*10 + int(r-'0')
	}
	return id, true
}

// OrderCards returns cards so a source-card is created before the card that uses it.
func OrderCards(cards []map[string]any) []map[string]any {
	byID := map[int]map[string]any{}
	for _, card := range cards {
		if id, ok := jsonx.Int(card["original_id"]); ok {
			byID[id] = card
		}
	}
	visiting := map[int]struct{}{}
	seen := map[int]struct{}{}
	var ordered []map[string]any
	var visit func(int)
	visit = func(id int) {
		if _, ok := seen[id]; ok {
			return
		}
		if _, ok := visiting[id]; ok {
			return
		}
		card, ok := byID[id]
		if !ok {
			return
		}
		visiting[id] = struct{}{}
		deps := map[int]struct{}{}
		collectSourceCards(card["dataset_query"], deps)
		collectSourceCards(card["visualization_settings"], deps)
		for dep := range deps {
			if _, ok := byID[dep]; ok {
				visit(dep)
			}
		}
		delete(visiting, id)
		seen[id] = struct{}{}
		ordered = append(ordered, card)
	}
	for _, card := range cards {
		if id, ok := jsonx.Int(card["original_id"]); ok {
			visit(id)
		}
	}
	for _, card := range cards {
		id, ok := jsonx.Int(card["original_id"])
		if !ok {
			ordered = append(ordered, card)
			continue
		}
		if _, ok := seen[id]; !ok {
			ordered = append(ordered, card)
		}
	}
	return ordered
}
