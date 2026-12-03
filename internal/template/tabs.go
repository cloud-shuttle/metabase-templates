package template

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/resolve"
)

func normalizeTabs(v any) []map[string]any {
	list, ok := jsonx.Slice(v)
	if !ok {
		return nil
	}
	var tabs []map[string]any
	for _, item := range list {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		id, ok := jsonx.Int(m["id"])
		name, okName := jsonx.String(m["name"])
		if !ok || !okName || name == "" {
			continue
		}
		pos, _ := jsonx.Int(m["position"])
		tabs = append(tabs, map[string]any{"id": id, "name": name, "position": pos})
	}
	sort.Slice(tabs, func(i, j int) bool {
		pi, _ := jsonx.Int(tabs[i]["position"])
		pj, _ := jsonx.Int(tabs[j]["position"])
		return pi < pj
	})
	return tabs
}

// TabPayload assigns temporary negative ids Metabase expects on a new dashboard.
func TabPayload(tabs []map[string]any) (ordered []map[string]any, oldToTemp map[int]int, defaultID any) {
	if len(tabs) == 0 {
		return nil, map[int]int{}, nil
	}
	tabs = append([]map[string]any(nil), tabs...)
	sort.Slice(tabs, func(i, j int) bool {
		pi, _ := jsonx.Int(tabs[i]["position"])
		pj, _ := jsonx.Int(tabs[j]["position"])
		return pi < pj
	})
	oldToTemp = map[int]int{}
	for i, tab := range tabs {
		temp := -(i + 1)
		old, _ := jsonx.Int(tab["id"])
		oldToTemp[old] = temp
		ordered = append(ordered, map[string]any{"id": temp, "name": tab["name"]})
	}
	return ordered, oldToTemp, ordered[0]["id"]
}

func resolveTabID(dc map[string]any, oldToTemp map[int]int, defaultID any) any {
	old, ok := jsonx.Int(dc["dashboard_tab_id"])
	if ok {
		if temp, ok := oldToTemp[old]; ok {
			return temp
		}
	}
	return defaultID
}

// Dashcards builds the PUT /dashboard/:id/cards payload.
// A parameter mapping that cannot be resolved is dropped on its own.
// The other mappings on that tile stay.
func Dashcards(placements []any, ctx *resolve.Ctx, tabs []map[string]any, questions map[int]map[string]any) ([]map[string]any, []map[string]any) {
	ordered, oldToTemp, defaultID := TabPayload(tabs)
	var out []map[string]any
	for i, placement := range placements {
		dc, ok := jsonx.Map(placement)
		if !ok {
			continue
		}
		tabID := resolveTabID(dc, oldToTemp, defaultID)
		if text := markdownText(dc); text != "" {
			vs := visualizationMap(dc["visualization_settings"])
			vs["text"] = text
			if _, ok := vs["virtual_card"]; !ok {
				vs["virtual_card"] = map[string]any{
					"name": nil, "dataset_query": map[string]any{}, "display": "text",
					"visualization_settings": map[string]any{}, "archived": false,
				}
			}
			entry := map[string]any{
				"id": -(i + 1), "row": dc["row"], "col": dc["col"],
				"size_x": dc["size_x"], "size_y": dc["size_y"],
				"parameter_mappings": []any{}, "visualization_settings": vs,
			}
			if tabID != nil {
				entry["dashboard_tab_id"] = tabID
			}
			out = append(out, entry)
			continue
		}
		ref, ok := jsonx.Int(dc["card_ref"])
		if !ok {
			continue
		}
		newID, ok := ctx.CardIDs[ref]
		if !ok {
			continue
		}
		pmCtx := *ctx
		pmCtx.CardName = fmtCard(ref)
		pmCtx.Mode = resolve.Strict
		mappings := resolveMappings(dc["parameter_mappings"], &pmCtx)
		ctx.Warnings = append(ctx.Warnings, pmCtx.Warnings...)
		vs := visualizationMap(dc["visualization_settings"])
		if card, ok := questions[ref]; ok && len(vs) > 0 {
			vizCtx := *ctx
			vizCtx.Mode = resolve.Lenient
			vizCtx.CardName = str(card["name"])
			if resolved, err := resolve.Apply(vs, &vizCtx); err == nil {
				if m, ok := jsonx.Map(resolved); ok {
					vs = m
				}
			}
			ctx.Warnings = append(ctx.Warnings, vizCtx.Warnings...)
		}
		entry := map[string]any{
			"id": -(i + 1), "card_id": newID,
			"row": dc["row"], "col": dc["col"], "size_x": dc["size_x"], "size_y": dc["size_y"],
			"parameter_mappings": mappings, "visualization_settings": vs,
		}
		if inline := dc["inline_parameters"]; inline != nil {
			inlineCtx := *ctx
			inlineCtx.Mode = resolve.Lenient
			if resolved, err := resolve.Apply(inline, &inlineCtx); err == nil {
				entry["inline_parameters"] = resolved
			}
			ctx.Warnings = append(ctx.Warnings, inlineCtx.Warnings...)
		}
		if series, ok := jsonx.Slice(dc["series"]); ok {
			entry["series"] = restoreSeries(series, ctx.CardIDs)
		}
		if tabID != nil {
			entry["dashboard_tab_id"] = tabID
		}
		out = append(out, entry)
	}
	return out, ordered
}

func restoreSeries(series []any, ids map[int]int) []any {
	out := make([]any, 0, len(series))
	for _, item := range series {
		m, ok := jsonx.Map(item)
		if !ok {
			out = append(out, item)
			continue
		}
		next := map[string]any{}
		for k, v := range m {
			next[k] = v
		}
		ref, hasRef := jsonx.Int(next["card_ref"])
		if !hasRef {
			ref, hasRef = jsonx.Int(next["id"])
		}
		if hasRef {
			if live, ok := ids[ref]; ok {
				next["id"] = live
			}
			delete(next, "card_ref")
		}
		out = append(out, next)
	}
	return out
}

func resolveMappings(raw any, ctx *resolve.Ctx) []any {
	list, ok := jsonx.Slice(coerceJSON(raw))
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(list))
	for _, item := range list {
		item = coerceJSON(item)
		resolved, err := resolve.Apply(item, ctx)
		if err != nil {
			ctx.Warnings = append(ctx.Warnings, err.Error())
			continue
		}
		pm, ok := jsonx.Map(resolved)
		if !ok {
			continue
		}
		if target, ok := jsonx.Slice(pm["target"]); ok {
			drop := false
			for _, part := range target {
				if part == nil {
					drop = true
					break
				}
			}
			if drop {
				continue
			}
		}
		if id, ok := jsonx.Int(pm["card_id"]); ok {
			if next, ok := ctx.CardIDs[id]; ok {
				pm["card_id"] = next
			}
		}
		out = append(out, pm)
	}
	return out
}

func coerceJSON(v any) any {
	s, ok := jsonx.String(v)
	if !ok {
		return v
	}
	s = strings.TrimSpace(s)
	if s == "" || (s[0] != '{' && s[0] != '[') {
		return v
	}
	parsed, err := jsonx.Unmarshal([]byte(s))
	if err != nil {
		return v
	}
	return parsed
}

func visualizationMap(v any) map[string]any {
	v = coerceJSON(v)
	if m, ok := jsonx.Map(v); ok {
		return cloneMap(m)
	}
	return map[string]any{}
}

func markdownText(dc map[string]any) string {
	if text := strings.TrimSpace(str(dc["text"])); text != "" {
		return text
	}
	if _, ok := jsonx.Int(dc["card_ref"]); ok {
		return ""
	}
	vs := visualizationMap(dc["visualization_settings"])
	if text := strings.TrimSpace(str(vs["text"])); text != "" {
		return text
	}
	return ""
}

func fmtCard(id int) string {
	return "pm:" + itoa(id)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// KeepTabIDs gives each template tab the id of the live tab it replaces, so a link to a tab
// (?tab=12-revenue) and a browser reload on a tab still land on it after an apply. Without
// this every apply sends new temporary ids, and Metabase deletes the old tabs and makes new ones.
// A template tab takes the live tab of the same name, else the next unused live tab in position
// order; a template tab left over keeps its temporary id and becomes a new tab. It returns the
// tabs to send and the temporary id to live id map for the dashcards.
func KeepTabIDs(ordered []map[string]any, live []map[string]any) ([]map[string]any, map[int]int) {
	remap := map[int]int{}
	if len(ordered) == 0 || len(live) == 0 {
		return ordered, remap
	}
	used := map[int]bool{}
	byName := map[string]int{}
	for _, tab := range live {
		id, _ := jsonx.Int(tab["id"])
		name, _ := jsonx.String(tab["name"])
		if _, seen := byName[name]; !seen {
			byName[name] = id
		}
	}
	out := make([]map[string]any, len(ordered))
	for i, tab := range ordered {
		out[i] = map[string]any{"id": tab["id"], "name": tab["name"]}
		name, _ := jsonx.String(tab["name"])
		if id, ok := byName[name]; ok && !used[id] {
			temp, _ := jsonx.Int(tab["id"])
			remap[temp], used[id] = id, true
			out[i]["id"] = id
		}
	}
	next := 0
	for i, tab := range ordered {
		temp, _ := jsonx.Int(tab["id"])
		if _, done := remap[temp]; done {
			continue
		}
		for next < len(live) {
			id, _ := jsonx.Int(live[next]["id"])
			next++
			if !used[id] {
				remap[temp], used[id] = id, true
				out[i]["id"] = id
				break
			}
		}
	}
	return out, remap
}

// LiveTabs reads the tabs a dashboard has now, in position order. An error or no tabs gives nil.
func LiveTabs(ctx context.Context, api API, dashboardID int) []map[string]any {
	body, err := api.Get(ctx, fmt.Sprintf("/dashboard/%d", dashboardID))
	if err != nil {
		return nil
	}
	root, ok := jsonx.Map(body)
	if !ok {
		return nil
	}
	return normalizeTabs(root["tabs"])
}
