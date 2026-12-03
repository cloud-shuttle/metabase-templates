package template

import (
	"fmt"
	"os"
	"path/filepath"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/profile"
	"metabase-templates/internal/resolve"
)

// Draft is a dashboard after profile rewrites and before id resolution.
type Draft struct {
	Name            string
	Description     string
	Parameters      any
	Tabs            []map[string]any
	Cards           []map[string]any
	Dashcards       []any
	Warnings        []string
	EnableEmbedding *bool
	EmbeddingParams any
	// CollectionPosition pins the dashboard when it is greater than zero.
	CollectionPosition *int
}

// Prepare applies the profile to a template without calling Metabase.
func Prepare(bundle *Bundle, prof *profile.Profile) (*Draft, error) {
	if prof == nil {
		prof = profile.Identity()
	}
	dash := cloneMap(bundle.Dashboard)
	name := str(dash["name"])
	if name == "" {
		return nil, fmt.Errorf("%s: dashboard has no name", bundle.Dir)
	}
	params := remapParameters(dash["parameters"], prof)
	params = prof.PatchParams(params, name)
	if err := enrichTabs(dash, bundle.Dir); err != nil {
		return nil, err
	}
	cards := make([]map[string]any, 0, len(bundle.Cards))
	for _, card := range bundle.Cards {
		card = cloneMap(card)
		cardName := str(card["name"])
		query := prof.PatchQuery(card["dataset_query"], cardName)
		card["dataset_query"] = query
		vs := card["visualization_settings"]
		if s, ok := jsonx.String(vs); ok {
			if parsed, err := jsonx.Unmarshal([]byte(s)); err == nil {
				vs = parsed
			}
		}
		card["visualization_settings"] = prof.PatchViz(vs, query)
		cards = append(cards, card)
	}
	draft := &Draft{
		Name:        name,
		Description: str(dash["description"]),
		Parameters:  params,
		Tabs:        normalizeTabs(dash["tabs"]),
		Cards:       cards,
		Dashcards:   dashcardList(dash["dashcards"]),
	}
	if enabled, ok := dash["enable_embedding"].(bool); ok {
		draft.EnableEmbedding = &enabled
	}
	if params, ok := dash["embedding_params"]; ok && params != nil {
		draft.EmbeddingParams = params
	}
	if pos, ok := jsonx.Int(dash["collection_position"]); ok && pos > 0 {
		draft.CollectionPosition = &pos
	}
	return draft, nil
}

func remapParameters(params any, prof *profile.Profile) any {
	list, ok := jsonx.Slice(params)
	if !ok || prof.Maps == nil {
		return params
	}
	out := make([]any, len(list))
	for i, item := range list {
		pm, ok := jsonx.Map(item)
		if !ok {
			out[i] = item
			continue
		}
		pm = cloneMap(pm)
		if slug, ok := jsonx.String(pm["slug"]); ok {
			pm["slug"] = prof.Maps.ParameterSlug(slug)
		}
		if name, ok := jsonx.String(pm["name"]); ok {
			slug := str(pm["slug"])
			pm["name"] = prof.Maps.ParameterLabel(slug, name)
		}
		out[i] = pm
	}
	return out
}

func enrichTabs(dash map[string]any, templateDir string) error {
	if tabs, ok := jsonx.Slice(dash["tabs"]); ok && len(tabs) > 0 {
		return nil
	}
	base := filepath.Base(templateDir)
	parent := filepath.Dir(templateDir)
	root := filepath.Dir(parent)
	oldPath := filepath.Join(root, "old", base, "dashboard.json")
	raw, err := os.ReadFile(oldPath)
	if err != nil {
		return nil
	}
	parsed, err := jsonx.Unmarshal(raw)
	if err != nil {
		return fmt.Errorf("old layout %s: %w", oldPath, err)
	}
	old, ok := jsonx.Map(parsed)
	if !ok {
		return nil
	}
	tabs := normalizeTabs(old["tabs"])
	if len(tabs) == 0 {
		return nil
	}
	dash["tabs"] = tabsToAny(tabs)
	type key struct {
		card, row, col, sx, sy int
	}
	placementTab := map[key]int{}
	for _, dc := range dashcardList(old["dashcards"]) {
		dm, ok := jsonx.Map(dc)
		if !ok {
			continue
		}
		cardID := dashcardCardID(dm)
		if cardID == 0 {
			continue
		}
		tab, ok := jsonx.Int(dm["dashboard_tab_id"])
		if !ok {
			continue
		}
		placementTab[key{cardID, intField(dm, "row"), intField(dm, "col"), intField(dm, "size_x"), intField(dm, "size_y")}] = tab
	}
	next := make([]any, 0)
	for _, dc := range dashcardList(dash["dashcards"]) {
		dm, ok := jsonx.Map(dc)
		if !ok {
			next = append(next, dc)
			continue
		}
		dm = cloneMap(dm)
		k := key{intField(dm, "card_ref"), intField(dm, "row"), intField(dm, "col"), intField(dm, "size_x"), intField(dm, "size_y")}
		if tab, ok := placementTab[k]; ok {
			dm["dashboard_tab_id"] = tab
		}
		next = append(next, dm)
	}
	dash["dashcards"] = next
	return nil
}

func dashcardCardID(dc map[string]any) int {
	if card, ok := jsonx.Map(dc["card"]); ok {
		if id, ok := jsonx.Int(card["id"]); ok {
			return id
		}
	}
	id, _ := jsonx.Int(dc["card_ref"])
	return id
}

// Resolved is a draft with placeholders bound to a target database.
type Resolved struct {
	Draft
	Skipped []string
}

// Resolve binds placeholders. cardIDs maps legacy card ids to the ids that
// will exist in the target collection. Pass a synthetic map for an offline bake.
func Resolve(draft *Draft, ctx *resolve.Ctx) (*Resolved, error) {
	if ctx.CardIDs == nil {
		ctx.CardIDs = map[int]int{}
	}
	out := &Resolved{Draft: Draft{
		Name:        draft.Name,
		Description: draft.Description,
		Tabs:        draft.Tabs,
	}}
	paramCtx := *ctx
	paramCtx.CardName = draft.Name + ":parameters"
	paramCtx.Mode = resolve.Strict
	params, err := resolve.Apply(draft.Parameters, &paramCtx)
	if err != nil {
		return nil, fmt.Errorf("parameters: %w", err)
	}
	out.Parameters = params
	out.Warnings = append(out.Warnings, paramCtx.Warnings...)

	for _, card := range OrderCards(draft.Cards) {
		cardCtx := *ctx
		cardCtx.Warnings = nil
		cardCtx.CardName = str(card["name"])
		cardCtx.Mode = resolve.Strict
		query, err := resolve.Apply(card["dataset_query"], &cardCtx)
		if err != nil {
			out.Skipped = append(out.Skipped, cardCtx.CardName)
			out.Warnings = append(out.Warnings, err.Error())
			continue
		}
		vizCtx := cardCtx
		vizCtx.Mode = resolve.Lenient
		vizCtx.Warnings = nil
		viz, err := resolve.Apply(card["visualization_settings"], &vizCtx)
		if err != nil {
			viz = map[string]any{}
			out.Warnings = append(out.Warnings, err.Error())
		}
		out.Warnings = append(out.Warnings, vizCtx.Warnings...)
		body := map[string]any{
			"name":                   cardCtx.CardName,
			"display":                card["display"],
			"dataset_query":          query,
			"visualization_settings": viz,
		}
		if desc := str(card["description"]); desc != "" {
			body["description"] = desc
		}
		next := cloneMap(card)
		next["dataset_query"] = query
		next["visualization_settings"] = viz
		next["_body"] = body
		out.Cards = append(out.Cards, next)
	}
	return out, nil
}

func cloneMap(m map[string]any) map[string]any {
	out, _ := jsonx.Map(jsonx.Clone(m))
	if out == nil {
		return map[string]any{}
	}
	return out
}

func str(v any) string {
	s, _ := jsonx.String(v)
	return s
}

func intField(m map[string]any, key string) int {
	n, _ := jsonx.Int(m[key])
	return n
}

func dashcardList(v any) []any {
	list, _ := jsonx.Slice(v)
	return list
}

func tabsToAny(tabs []map[string]any) []any {
	out := make([]any, len(tabs))
	for i, tab := range tabs {
		out[i] = tab
	}
	return out
}
