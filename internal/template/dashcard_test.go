package template

import (
	"testing"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile/marts"
	"metabase-templates/internal/resolve"
)

func TestOneBadMappingDoesNotDropTheOthers(t *testing.T) {
	ctx := &resolve.Ctx{
		DBID: 36,
		Meta: &metabase.Metadata{Tables: map[string]metabase.Table{
			"mart_orders": {ID: 11, Fields: map[string]int{"status": 201}},
		}},
		Maps:    marts.Maps(),
		CardIDs: map[int]int{726: 9001},
		Mode:    resolve.Strict,
	}
	placements := []any{
		map[string]any{
			"card_ref": 726,
			"row":      0, "col": 0, "size_x": 6, "size_y": 4,
			"parameter_mappings": []any{
				map[string]any{
					"parameter_id": "ok",
					"card_id":      726,
					"target":       []any{"dimension", []any{"field", "{{field:reporting_orders.order_status}}", map[string]any{}}, map[string]any{}},
				},
				map[string]any{
					"parameter_id": "bad",
					"card_id":      726,
					"target":       []any{"dimension", []any{"field", "{{field:reporting_orders.missing}}", map[string]any{}}, map[string]any{}},
				},
			},
		},
	}
	cards, _ := Dashcards(placements, ctx, nil, nil)
	if len(cards) != 1 {
		t.Fatalf("dashcards = %d", len(cards))
	}
	mappings, _ := jsonx.Slice(cards[0]["parameter_mappings"])
	if len(mappings) != 1 {
		t.Fatalf("mappings = %#v warnings=%v", mappings, ctx.Warnings)
	}
	pm, _ := jsonx.Map(mappings[0])
	if str(pm["parameter_id"]) != "ok" {
		t.Fatalf("kept the wrong mapping: %#v", pm)
	}
	if id, _ := jsonx.Int(pm["card_id"]); id != 9001 {
		t.Fatalf("card id = %d", id)
	}
}

func TestTabsGetTemporaryIDs(t *testing.T) {
	ordered, oldToTemp, def := TabPayload([]map[string]any{
		{"id": 4, "name": "Weekly", "position": 1},
		{"id": 3, "name": "Monthly", "position": 0},
	})
	if len(ordered) != 2 {
		t.Fatalf("tabs %#v", ordered)
	}
	if oldToTemp[3] != -1 || oldToTemp[4] != -2 {
		t.Fatalf("id map %#v", oldToTemp)
	}
	if def != -1 {
		t.Fatalf("default %#v", def)
	}
}

func TestOrderCardsCreatesDependenciesFirst(t *testing.T) {
	cards := []map[string]any{
		{"original_id": 2, "dataset_query": map[string]any{"stages": []any{map[string]any{"source-card": 1}}}},
		{"original_id": 1, "dataset_query": map[string]any{}},
	}
	ordered := OrderCards(cards)
	first, _ := jsonx.Int(ordered[0]["original_id"])
	if first != 1 {
		t.Fatalf("first card = %d", first)
	}
}

func TestApplyKeepsTheLiveTabIDs(t *testing.T) {
	ordered := []map[string]any{{"id": -1, "name": "Summary"}, {"id": -2, "name": "Revenue"}, {"id": -3, "name": "Data Check"}, {"id": -4, "name": "Extra"}}
	live := []map[string]any{{"id": 30, "name": "Cover", "position": 0}, {"id": 31, "name": "Revenue", "position": 1}, {"id": 32, "name": "Reconciliation", "position": 2}}
	tabs, remap := KeepTabIDs(ordered, live)
	// Revenue keeps its own id by name; the renamed tabs take the unused live tabs in order; one too many stays new
	want := map[int]int{-1: 30, -2: 31, -3: 32}
	for temp, id := range want {
		if remap[temp] != id {
			t.Fatalf("tab %d took %d, want %d (%#v)", temp, remap[temp], id, remap)
		}
	}
	if _, ok := remap[-4]; ok {
		t.Fatalf("a tab with no live tab left should stay new: %#v", remap)
	}
	if id, _ := jsonx.Int(tabs[3]["id"]); id != -4 {
		t.Fatalf("new tab id %v", tabs[3]["id"])
	}
	if id, _ := jsonx.Int(tabs[0]["id"]); id != 30 {
		t.Fatalf("first tab id %v", tabs[0]["id"])
	}
}
