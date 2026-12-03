package template

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/resolve"
)

// Export writes one dashboard as a modular template.
// Field and table ids from databaseID become {{field:}} and {{table:}} placeholders.
func Export(ctx context.Context, api API, dashboardID, databaseID int, tables map[int]resolve.TableRef, outDir, depsDir string) (string, error) {
	body, err := api.Get(ctx, "/dashboard/"+strconv.Itoa(dashboardID))
	if err != nil {
		return "", err
	}
	dash, ok := jsonx.Map(body)
	if !ok {
		return "", fmt.Errorf("dashboard %d: response was not an object", dashboardID)
	}
	meta, cards := modularize(dash, databaseID, tables)
	if body, err := api.Get(ctx, "/session/properties"); err == nil {
		if tag := versionTag(body); tag != "" {
			meta["metabase_version"] = tag
		}
	}
	full := make([]map[string]any, 0, len(cards))
	seen := map[int]struct{}{}
	var walkDeps func(map[string]any) error
	walkDeps = func(card map[string]any) error {
		found := map[int]struct{}{}
		collectSourceCards(card["dataset_query"], found)
		collectSourceCards(card["visualization_settings"], found)
		for id := range found {
			if _, ok := seen[id]; ok {
				continue
			}
			dep, err := fetchCard(ctx, api, id, databaseID, tables)
			if err != nil {
				return err
			}
			seen[id] = struct{}{}
			if depsDir != "" {
				if err := writeDep(depsDir, dep); err != nil {
					return err
				}
			}
			if err := walkDeps(dep); err != nil {
				return err
			}
		}
		return nil
	}
	for _, card := range cards {
		id, _ := jsonx.Int(card["original_id"])
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		fullCard, err := fetchCard(ctx, api, id, databaseID, tables)
		if err != nil {
			return "", err
		}
		seen[id] = struct{}{}
		full = append(full, fullCard)
		if err := walkDeps(fullCard); err != nil {
			return "", err
		}
	}
	names := map[int]string{}
	nameOf := func(id int) string {
		if name, ok := names[id]; ok {
			return name
		}
		body, err := api.Get(ctx, "/dashboard/"+strconv.Itoa(id))
		if err != nil {
			names[id] = ""
			return ""
		}
		dash, _ := jsonx.Map(body)
		names[id] = str(dash["name"])
		return names[id]
	}
	if rewritten, ok := RewriteDashboardLinks(meta, nameOf).(map[string]any); ok {
		meta = rewritten
	}
	for i := range full {
		if rewritten, ok := RewriteDashboardLinks(full[i], nameOf).(map[string]any); ok {
			full[i] = rewritten
		}
	}
	if err := pullQuestionLinks(ctx, api, databaseID, tables, depsDir, meta, &full, seen); err != nil {
		return "", err
	}
	name := str(meta["name"])
	dirName := fmt.Sprintf("%d_%s", dashboardID, safeDir(name))
	dir := filepath.Join(outDir, dirName)
	if err := Write(dir, meta, full); err != nil {
		return "", err
	}
	return dir, nil
}

func fetchCard(ctx context.Context, api API, id, databaseID int, tables map[int]resolve.TableRef) (map[string]any, error) {
	body, err := api.Get(ctx, "/card/"+strconv.Itoa(id))
	if err != nil {
		return nil, err
	}
	card, ok := jsonx.Map(body)
	if !ok {
		return nil, fmt.Errorf("card %d: response was not an object", id)
	}
	out := map[string]any{
		"original_id":            id,
		"name":                   card["name"],
		"description":            card["description"],
		"display":                card["display"],
		"dataset_query":          resolve.Templatize(card["dataset_query"], databaseID, tables),
		"visualization_settings": resolve.Templatize(card["visualization_settings"], databaseID, tables),
	}
	if kind, ok := jsonx.String(card["type"]); ok && kind != "" {
		out["type"] = kind
	}
	if enabled, ok := card["enable_embedding"].(bool); ok {
		out["enable_embedding"] = enabled
	}
	return out, nil
}

func writeDep(dir string, card map[string]any) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	id, _ := jsonx.Int(card["original_id"])
	raw, err := jsonx.MarshalIndent(card)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, strconv.Itoa(id)+".json"), append(raw, '\n'), 0o644)
}

func modularize(dash map[string]any, databaseID int, tables map[int]resolve.TableRef) (map[string]any, []map[string]any) {
	var cards []map[string]any
	seen := map[int]struct{}{}
	var placements []any
	for _, item := range dashcardList(dash["dashcards"]) {
		dc, ok := jsonx.Map(item)
		if !ok {
			continue
		}
		placement := map[string]any{
			"row":                    dc["row"],
			"col":                    dc["col"],
			"size_x":                 firstPresent(dc, "size_x", "sizeX"),
			"size_y":                 firstPresent(dc, "size_y", "sizeY"),
			"parameter_mappings":     resolve.Templatize(dc["parameter_mappings"], databaseID, tables),
			"visualization_settings": resolve.Templatize(dc["visualization_settings"], databaseID, tables),
		}
		if inline := dc["inline_parameters"]; inline != nil {
			placement["inline_parameters"] = resolve.Templatize(inline, databaseID, tables)
		}
		if series := dc["series"]; series != nil {
			placement["series"] = templateSeries(series)
		}
		if tab, ok := jsonx.Int(dc["dashboard_tab_id"]); ok {
			placement["dashboard_tab_id"] = tab
		}
		if text := str(dc["text"]); text != "" {
			placement["text"] = text
		}
		card, _ := jsonx.Map(dc["card"])
		cardID, hasCard := jsonx.Int(card["id"])
		if hasCard {
			placement["card_ref"] = cardID
		} else if markdownText(dc) != "" {
			placement["card_ref"] = nil
		} else {
			continue
		}
		placements = append(placements, placement)
		if !hasCard {
			continue
		}
		if _, ok := seen[cardID]; ok {
			continue
		}
		seen[cardID] = struct{}{}
		cards = append(cards, map[string]any{"original_id": cardID, "name": card["name"]})
	}
	meta := map[string]any{
		"name":        dash["name"],
		"description": dash["description"],
		"parameters":  resolve.Templatize(dash["parameters"], databaseID, tables),
		"tabs":        normalizeTabs(dash["tabs"]),
		"dashcards":   placements,
	}
	// A positive collection_position is how Metabase pins an item in its collection.
	if pos, ok := jsonx.Int(dash["collection_position"]); ok && pos > 0 {
		meta["collection_position"] = pos
	}
	if enabled, ok := dash["enable_embedding"].(bool); ok {
		meta["enable_embedding"] = enabled
	}
	if params, ok := dash["embedding_params"]; ok && params != nil {
		meta["embedding_params"] = params
	}
	return meta, cards
}

func pullQuestionLinks(ctx context.Context, api API, databaseID int, tables map[int]resolve.TableRef, depsDir string, meta map[string]any, cards *[]map[string]any, seen map[int]struct{}) error {
	found := map[int]struct{}{}
	collectSourceCards(meta, found)
	for _, card := range *cards {
		collectSourceCards(card, found)
	}
	for id := range found {
		if _, ok := seen[id]; ok {
			continue
		}
		dep, err := fetchCard(ctx, api, id, databaseID, tables)
		if err != nil {
			return err
		}
		seen[id] = struct{}{}
		if depsDir != "" {
			if err := writeDep(depsDir, dep); err != nil {
				return err
			}
		}
	}
	return nil
}

func templateSeries(series any) any {
	list, ok := jsonx.Slice(series)
	if !ok {
		return series
	}
	out := make([]any, len(list))
	for i, item := range list {
		m, ok := jsonx.Map(item)
		if !ok {
			out[i] = item
			continue
		}
		next := map[string]any{}
		for k, v := range m {
			next[k] = v
		}
		if id, ok := jsonx.Int(next["id"]); ok {
			next["card_ref"] = id
			delete(next, "id")
		}
		out[i] = next
	}
	return out
}

func firstPresent(m map[string]any, keys ...string) any {
	for _, key := range keys {
		if m[key] != nil {
			return m[key]
		}
	}
	return nil
}

func versionTag(body any) string {
	root, ok := jsonx.Map(body)
	if !ok {
		return ""
	}
	version, ok := jsonx.Map(root["version"])
	if !ok {
		return ""
	}
	tag, _ := jsonx.String(version["tag"])
	return tag
}

func safeDir(name string) string {
	name = strings.NewReplacer(" ", "_", "/", "_", "?", "", "&", "and", ":", "_").Replace(name)
	if name == "" {
		return "dashboard"
	}
	return name
}

// FieldIndex builds the export-time table index from live metadata.
func FieldIndex(meta *metabase.Metadata) map[int]resolve.TableRef {
	out := map[int]resolve.TableRef{}
	if meta == nil {
		return out
	}
	for name, table := range meta.Tables {
		fields := map[int]string{}
		for field, id := range table.Fields {
			fields[id] = field
		}
		out[table.ID] = resolve.TableRef{Name: name, Fields: fields}
	}
	return out
}
