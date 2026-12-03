package template

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile"
	"metabase-templates/internal/resolve"
)

// Diff lists what an apply would create or change. It does not write to Metabase.
func Diff(ctx context.Context, api API, draft *Draft, dbID int, meta *metabase.Metadata, prof *profile.Profile, state State) ([]string, error) {
	if prof == nil {
		prof = profile.Identity()
	}
	if state.DashboardID == 0 {
		return []string{fmt.Sprintf("create dashboard %q (%d cards)", draft.Name, len(draft.Cards))}, nil
	}
	var lines []string
	base := resolveContext(dbID, meta, prof, draft.Name)
	ids := state.cardMap()
	base.CardIDs = ids
	paramCtx := base
	paramCtx.CardName = draft.Name + ":parameters"
	params, err := resolve.Apply(draft.Parameters, &paramCtx)
	if err != nil {
		return nil, err
	}
	live, err := api.Get(ctx, fmt.Sprintf("/dashboard/%d", state.DashboardID))
	if err != nil {
		return nil, err
	}
	liveDash, _ := jsonx.Map(live)
	if !jsonEqual(liveDash["parameters"], params) {
		lines = append(lines, fmt.Sprintf("update dashboard %q filters", draft.Name))
	}
	for _, card := range OrderCards(draft.Cards) {
		orig, _ := jsonx.Int(card["original_id"])
		name := str(card["name"])
		cardCtx := base
		cardCtx.CardIDs = ids
		cardCtx.CardName = name
		cardCtx.Mode = resolve.Strict
		query, err := resolve.Apply(card["dataset_query"], &cardCtx)
		if err != nil {
			lines = append(lines, fmt.Sprintf("skip card %q: %s", name, err.Error()))
			continue
		}
		liveID, ok := ids[orig]
		if !ok || liveID == 0 {
			lines = append(lines, fmt.Sprintf("create card %q", name))
			continue
		}
		body, err := api.Get(ctx, fmt.Sprintf("/card/%d", liveID))
		if err != nil {
			return nil, err
		}
		liveCard, _ := jsonx.Map(body)
		viz, _ := resolve.Apply(card["visualization_settings"], &cardCtx)
		viz = BindQuestionLinks(viz, ids)
		if str(liveCard["name"]) != name || str(liveCard["display"]) != str(card["display"]) || !sameQuery(liveCard["dataset_query"], query) || vizSignature(liveCard["visualization_settings"]) != vizSignature(viz) {
			lines = append(lines, fmt.Sprintf("update card %q", name))
		}
	}
	if len(lines) == 0 {
		lines = append(lines, fmt.Sprintf("dashboard %q is unchanged", draft.Name))
	}
	return lines, nil
}

// Stamp records the signature of what this apply wrote, so a later apply can
// tell a Metabase edit from a template change.
func Stamp(draft *Draft, dbID int, meta *metabase.Metadata, prof *profile.Profile, state State) (State, error) {
	if prof == nil {
		prof = profile.Identity()
	}
	base := resolveContext(dbID, meta, prof, draft.Name)
	base.CardIDs = state.cardMap()
	paramCtx := base
	params, err := resolve.Apply(draft.Parameters, &paramCtx)
	if err != nil {
		return state, err
	}
	state.Parameters = parameterSignature(params)
	byOrig := map[int]int{}
	for i, card := range state.Cards {
		byOrig[card.OriginalID] = i
	}
	for _, card := range draft.Cards {
		orig, _ := jsonx.Int(card["original_id"])
		idx, ok := byOrig[orig]
		if !ok {
			continue
		}
		cardCtx := base
		cardCtx.CardName = str(card["name"])
		cardCtx.Mode = resolve.Strict
		query, err := resolve.Apply(card["dataset_query"], &cardCtx)
		if err != nil {
			continue
		}
		viz, _ := resolve.Apply(card["visualization_settings"], &cardCtx)
		viz = BindQuestionLinks(viz, base.CardIDs)
		state.Cards[idx].Signature = cardSignature(str(card["name"]), str(card["display"]), query, viz)
	}
	return state, nil
}

// Drift reports cards and filters edited in Metabase since the last apply.
// Cards without a stored signature are ignored, so an older applied.json still applies.
func Drift(ctx context.Context, api API, draft *Draft, state State) ([]string, error) {
	if state.DashboardID == 0 {
		return nil, nil
	}
	var lines []string
	if state.Parameters != "" {
		live, err := api.Get(ctx, fmt.Sprintf("/dashboard/%d", state.DashboardID))
		if err != nil {
			return nil, err
		}
		dash, _ := jsonx.Map(live)
		if parameterSignature(dash["parameters"]) != state.Parameters {
			lines = append(lines, fmt.Sprintf("dashboard %q filters were edited in Metabase", draft.Name))
		}
	}
	names := map[int]string{}
	for _, card := range draft.Cards {
		if id, ok := jsonx.Int(card["original_id"]); ok {
			names[id] = str(card["name"])
		}
	}
	for _, card := range state.Cards {
		if card.Signature == "" || card.ID == 0 {
			continue
		}
		body, err := api.Get(ctx, fmt.Sprintf("/card/%d", card.ID))
		if err != nil {
			return nil, err
		}
		live, _ := jsonx.Map(body)
		got := cardSignature(str(live["name"]), str(live["display"]), live["dataset_query"], live["visualization_settings"])
		if got != card.Signature {
			name := names[card.OriginalID]
			if name == "" {
				name = str(live["name"])
			}
			lines = append(lines, fmt.Sprintf("card %q was edited in Metabase", name))
		}
	}
	return lines, nil
}

func cardSignature(name, display string, query, viz any) string {
	f := queryFacts(query)
	return strings.Join([]string{
		name,
		display,
		fmt.Sprint(f.db),
		joinInts(f.tables),
		strings.Join(f.aggs, ","),
		strings.Join(f.breakouts, ","),
		strings.Join(f.filters, ","),
		vizSignature(viz),
	}, "\n")
}

func parameterSignature(v any) string {
	list, ok := jsonx.Slice(v)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(list))
	for _, item := range list {
		m, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		parts = append(parts, str(m["slug"])+"="+str(m["type"])+"="+fmt.Sprint(m["default"]))
	}
	return strings.Join(parts, "|")
}

func joinInts(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	return strings.Join(parts, ",")
}

// sameQuery treats Metabase's stored MBQL and the legacy query we posted as the
// same card when they use the same database, source tables, and aggregations.
func sameQuery(live, wanted any) bool {
	a := queryFacts(live)
	b := queryFacts(wanted)
	if a.db != b.db || len(a.tables) != len(b.tables) || len(a.aggs) != len(b.aggs) || len(a.breakouts) != len(b.breakouts) || len(a.filters) != len(b.filters) {
		return false
	}
	for i := range a.tables {
		if a.tables[i] != b.tables[i] {
			return false
		}
	}
	for i := range a.aggs {
		if a.aggs[i] != b.aggs[i] {
			return false
		}
	}
	for i := range a.breakouts {
		if a.breakouts[i] != b.breakouts[i] {
			return false
		}
	}
	for i := range a.filters {
		if a.filters[i] != b.filters[i] {
			return false
		}
	}
	return true
}

type facts struct {
	db        int
	tables    []int
	aggs      []string
	breakouts []string
	filters   []string
}

func queryFacts(v any) facts {
	var out facts
	var walk func(any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if id, ok := jsonx.Int(t["database"]); ok {
				out.db = id
			}
			if id, ok := jsonx.Int(t["source-table"]); ok {
				out.tables = append(out.tables, id)
			}
			if rows, ok := jsonx.Slice(t["breakout"]); ok {
				for _, row := range rows {
					out.breakouts = append(out.breakouts, valueSignature(row))
				}
			}
			if rows, ok := jsonx.Slice(t["filters"]); ok {
				for _, row := range rows {
					out.filters = append(out.filters, valueSignature(row))
				}
				sort.Strings(out.filters)
			}
			if ag, ok := jsonx.Slice(t["aggregation"]); ok {
				for _, clause := range ag {
					if row, ok := jsonx.Slice(clause); ok && len(row) > 0 {
						if op, ok := jsonx.String(row[0]); ok {
							out.aggs = append(out.aggs, op)
						}
					}
				}
			}
			for key, child := range t {
				if key == "aggregation" || key == "breakout" || key == "filters" {
					continue
				}
				walk(child)
			}
		case []any:
			for _, child := range t {
				walk(child)
			}
		}
	}
	walk(v)
	return out
}

func valueSignature(v any) string {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for key := range t {
			if key == "lib/uuid" || key == "base-type" || key == "effective-type" || key == "lib/type" {
				continue
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, key+"="+valueSignature(t[key]))
		}
		return strings.Join(parts, ",")
	case []any:
		if len(t) > 0 && str(t[0]) == "field" {
			return "field:" + fmt.Sprint(t[len(t)-1])
		}
		parts := make([]string, 0, len(t))
		for _, item := range t {
			if part := valueSignature(item); part != "" {
				parts = append(parts, part)
			}
		}
		return strings.Join(parts, ":")
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		if id, ok := jsonx.Int(t); ok {
			return fmt.Sprint(id)
		}
		return ""
	}
}

// vizSignature is the chart state a person edits: dimensions, metrics, stacking, and click behavior.
func vizSignature(v any) string {
	m, ok := jsonx.Map(v)
	if !ok {
		return ""
	}
	var parts []string
	if dims, ok := jsonx.Slice(m["graph.dimensions"]); ok {
		parts = append(parts, "dims="+joinAny(dims))
	}
	if metrics, ok := jsonx.Slice(m["graph.metrics"]); ok {
		parts = append(parts, "metrics="+joinAny(metrics))
	}
	if stack := str(m["stackable.stack_type"]); stack != "" {
		parts = append(parts, "stack="+stack)
	}
	if cb, ok := jsonx.Map(m["click_behavior"]); ok {
		target := fmt.Sprint(cb["targetId"])
		parts = append(parts, "click="+str(cb["linkType"])+":"+target)
	}
	return strings.Join(parts, "|")
}

func joinAny(items []any) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = fmt.Sprint(item)
	}
	return strings.Join(parts, ",")
}

func jsonEqual(a, b any) bool {
	left, errA := jsonx.Marshal(a)
	right, errB := jsonx.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(left) == string(right)
}
