package template

import (
	"context"
	"fmt"
	"sort"
	"time"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile"
	"metabase-templates/internal/resolve"
)

// API is the slice of the Metabase client deploy needs.
type API interface {
	Get(ctx context.Context, path string) (any, error)
	Post(ctx context.Context, path string, body any) (any, error)
	Put(ctx context.Context, path string, body any, timeout time.Duration) (any, error)
	List(ctx context.Context, path string) ([]any, error)
	ReplaceDashcards(ctx context.Context, dashboardID int, cards []map[string]any, tabs []map[string]any) ([]string, error)
}

// Result is one deployed dashboard.
type Result struct {
	DashboardID int
	Created     int
	Updated     bool
	Skipped     []string
	Warnings    []string
	State       State
}

// Options controls one apply.
// Replace archives an older dashboard of the same name after the new grid is saved.
// State, when it has a dashboard id, updates that dashboard instead of creating one.
type Options struct {
	Suffix  string
	Replace bool
	State   State
	// Pin sets collection_position when the template has none, which pins the
	// dashboard first in its collection. A saved collection_position is always sent.
	Pin bool
	// DashboardID resolves a {{dashboard:Name}} click-behavior link.
	DashboardID func(name string) (int, bool)
}

// Deploy creates or updates a dashboard. A failed create archives only the
// dashboard this run created. A failed update leaves the existing dashboard in place.
func Deploy(ctx context.Context, api API, draft *Draft, dbID int, meta *metabase.Metadata, prof *profile.Profile, collectionID, questionsID int, opts Options) (*Result, error) {
	if prof == nil {
		prof = profile.Identity()
	}
	if opts.Suffix == "" {
		opts.Suffix = " (V2)"
	}
	name := draft.Name + opts.Suffix
	fresh := opts.State.DashboardID == 0
	var dashID int
	if fresh {
		created, err := api.Post(ctx, "/dashboard", embeddingFields(map[string]any{
			"name":          name,
			"collection_id": collectionID,
			"description":   draft.Description,
			"parameters":    []any{},
		}, draft))
		if err != nil {
			return nil, err
		}
		createdMap, _ := jsonx.Map(created)
		id, ok := jsonx.Int(createdMap["id"])
		if !ok {
			return nil, fmt.Errorf("create dashboard: response had no id")
		}
		dashID = id
	} else {
		dashID = opts.State.DashboardID
		if _, err := api.Put(ctx, fmt.Sprintf("/dashboard/%d", dashID), embeddingFields(map[string]any{
			"name":          name,
			"collection_id": collectionID,
			"description":   draft.Description,
		}, draft), 0); err != nil {
			return nil, err
		}
	}

	result := &Result{DashboardID: dashID, Updated: !fresh, Warnings: append([]string{}, draft.Warnings...)}
	var createdCards []int
	success := false
	defer func() {
		if success || !fresh {
			return
		}
		_, _ = api.Put(ctx, fmt.Sprintf("/dashboard/%d", dashID), map[string]any{"archived": true}, 0)
		for _, id := range createdCards {
			_, _ = api.Put(ctx, fmt.Sprintf("/card/%d", id), map[string]any{"archived": true}, 0)
		}
	}()

	ids := opts.State.cardMap()
	base := resolveContext(dbID, meta, prof, draft.Name)
	questions := map[int]map[string]any{}
	for _, card := range OrderCards(draft.Cards) {
		orig, _ := jsonx.Int(card["original_id"])
		cardCtx := base
		cardCtx.CardIDs = ids
		cardCtx.CardName = str(card["name"])
		cardCtx.Mode = resolve.Strict
		query, err := resolve.Apply(card["dataset_query"], &cardCtx)
		if err != nil {
			result.Skipped = append(result.Skipped, cardCtx.CardName)
			result.Warnings = append(result.Warnings, err.Error())
			continue
		}
		vizCtx := cardCtx
		vizCtx.Mode = resolve.Lenient
		viz, err := resolve.Apply(card["visualization_settings"], &vizCtx)
		if err != nil {
			viz = map[string]any{}
		}
		result.Warnings = append(result.Warnings, vizCtx.Warnings...)
		if opts.DashboardID != nil {
			viz = BindDashboardLinks(viz, opts.DashboardID)
		}
		viz = BindQuestionLinks(viz, ids)
		body := cardBody(cardCtx.CardName, card, query, viz, questionsID)
		var liveID int
		if existing, ok := ids[orig]; ok && existing != 0 {
			if _, err := api.Put(ctx, fmt.Sprintf("/card/%d", existing), body, 0); err != nil {
				return nil, fmt.Errorf("card %s: %w", cardCtx.CardName, err)
			}
			liveID = existing
		} else {
			posted, err := api.Post(ctx, "/card", body)
			if err != nil {
				return nil, fmt.Errorf("card %s: %w", cardCtx.CardName, err)
			}
			pm, _ := jsonx.Map(posted)
			id, ok := jsonx.Int(pm["id"])
			if !ok {
				return nil, fmt.Errorf("card %s: response had no id", cardCtx.CardName)
			}
			liveID = id
			createdCards = append(createdCards, id)
		}
		ids[orig] = liveID
		questions[orig] = card
	}
	result.Created = len(createdCards)
	result.State = State{DashboardID: dashID, Version: opts.State.Version}
	for orig, id := range ids {
		result.State.Cards = append(result.State.Cards, StateCard{OriginalID: orig, ID: id})
	}
	sort.Slice(result.State.Cards, func(i, j int) bool {
		return result.State.Cards[i].OriginalID < result.State.Cards[j].OriginalID
	})

	paramCtx := base
	paramCtx.CardIDs = ids
	paramCtx.CardName = draft.Name + ":parameters"
	params, err := resolve.Apply(draft.Parameters, &paramCtx)
	if err != nil {
		return nil, fmt.Errorf("parameters: %w", err)
	}
	if _, err := api.Put(ctx, fmt.Sprintf("/dashboard/%d", dashID), map[string]any{"parameters": params}, 0); err != nil {
		return nil, err
	}

	cardCtx := base
	cardCtx.CardIDs = ids
	dashcards, orderedTabs := Dashcards(draft.Dashcards, &cardCtx, draft.Tabs, questions)
	if !fresh {
		var remap map[int]int
		orderedTabs, remap = KeepTabIDs(orderedTabs, LiveTabs(ctx, api, dashID))
		for i := range dashcards {
			if temp, ok := jsonx.Int(dashcards[i]["dashboard_tab_id"]); ok {
				if id, ok := remap[temp]; ok {
					dashcards[i]["dashboard_tab_id"] = id
				}
			}
		}
	}
	for i := range dashcards {
		if vs, ok := dashcards[i]["visualization_settings"]; ok {
			vs = BindQuestionLinks(vs, ids)
			if opts.DashboardID != nil {
				vs = BindDashboardLinks(vs, opts.DashboardID)
			}
			dashcards[i]["visualization_settings"] = vs
		}
	}
	result.Warnings = append(result.Warnings, cardCtx.Warnings...)
	refs := 0
	for _, placement := range draft.Dashcards {
		if dc, ok := jsonx.Map(placement); ok {
			if _, ok := jsonx.Int(dc["card_ref"]); ok {
				refs++
			}
		}
	}
	if refs > 0 && len(dashcards) == 0 {
		return nil, fmt.Errorf("dashboard %q: created %d cards but wired 0 of %d placements", draft.Name, len(createdCards), refs)
	}
	if len(dashcards) > 0 {
		notes, err := api.ReplaceDashcards(ctx, dashID, dashcards, orderedTabs)
		result.Warnings = append(result.Warnings, notes...)
		if err != nil {
			return nil, err
		}
	}

	if pos, ok := pinPosition(draft, opts); ok {
		if _, err := api.Put(ctx, fmt.Sprintf("/dashboard/%d", dashID), map[string]any{
			"collection_position": pos,
		}, 0); err != nil {
			return nil, fmt.Errorf("pin dashboard: %w", err)
		}
	}

	if opts.Replace {
		if err := archivePrevious(ctx, api, collectionID, name, dashID); err != nil {
			result.Warnings = append(result.Warnings, err.Error())
		}
	}
	success = true
	return result, nil
}

// pinPosition is the collection_position Metabase stores on a pinned dashboard.
// The template position wins. Pin places a dashboard with no saved position first.
func pinPosition(draft *Draft, opts Options) (int, bool) {
	if draft != nil && draft.CollectionPosition != nil && *draft.CollectionPosition > 0 {
		return *draft.CollectionPosition, true
	}
	if opts.Pin {
		return 1, true
	}
	return 0, false
}

func embeddingFields(body map[string]any, draft *Draft) map[string]any {
	if draft.EnableEmbedding != nil {
		body["enable_embedding"] = *draft.EnableEmbedding
	}
	if draft.EmbeddingParams != nil {
		body["embedding_params"] = draft.EmbeddingParams
	}
	return body
}

func cardBody(name string, card map[string]any, query, viz any, questionsID int) map[string]any {
	body := map[string]any{
		"name":                   name,
		"display":                card["display"],
		"collection_id":          questionsID,
		"dataset_query":          query,
		"visualization_settings": viz,
	}
	if desc := str(card["description"]); desc != "" {
		body["description"] = desc
	}
	if kind := str(card["type"]); kind != "" {
		body["type"] = kind
	}
	if enabled, ok := card["enable_embedding"].(bool); ok {
		body["enable_embedding"] = enabled
	}
	return body
}

func resolveContext(dbID int, meta *metabase.Metadata, prof *profile.Profile, card string) resolve.Ctx {
	return resolve.Ctx{
		DBID:              dbID,
		Meta:              meta,
		Maps:              prof.Maps,
		CardName:          card,
		EngagementSources: prof.Engage,
		LookupJoinAlias:   prof.LookupAlias,
		LookupTable:       prof.LookupTable,
		RewriteSQL: func(sql string) string {
			return prof.RewriteSQL(sql, meta)
		},
	}
}

func archivePrevious(ctx context.Context, api API, collectionID int, name string, keep int) error {
	items, err := api.List(ctx, fmt.Sprintf("/collection/%d/items", collectionID))
	if err != nil {
		return fmt.Errorf("list collection before archive: %w", err)
	}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok || str(m["model"]) != "dashboard" || str(m["name"]) != name {
			continue
		}
		id, ok := jsonx.Int(m["id"])
		if !ok || id == keep {
			continue
		}
		if archived, _ := m["archived"].(bool); archived {
			continue
		}
		if _, err := api.Put(ctx, fmt.Sprintf("/dashboard/%d", id), map[string]any{"archived": true}, 0); err != nil {
			return fmt.Errorf("archive previous dashboard %d: %w", id, err)
		}
	}
	return nil
}

// EnsureCollection returns the id of a collection with this name under parent.
// parentID 0 means the root.
func EnsureCollection(ctx context.Context, api API, name string, parentID int) (int, error) {
	items, err := api.List(ctx, "/collection")
	if err != nil {
		return 0, err
	}
	for _, item := range items {
		m, ok := jsonx.Map(item)
		if !ok || str(m["name"]) != name {
			continue
		}
		parent, hasParent := jsonx.Int(m["parent_id"])
		if parentID == 0 && !hasParent || parent == parentID {
			id, ok := jsonx.Int(m["id"])
			if ok {
				return id, nil
			}
		}
	}
	payload := map[string]any{"name": name, "color": "#509EE3"}
	if parentID != 0 {
		payload["parent_id"] = parentID
	}
	created, err := api.Post(ctx, "/collection", payload)
	if err != nil {
		return 0, err
	}
	m, _ := jsonx.Map(created)
	id, ok := jsonx.Int(m["id"])
	if !ok {
		return 0, fmt.Errorf("create collection %q: response had no id", name)
	}
	return id, nil
}
