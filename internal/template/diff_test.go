package template

import "testing"

func TestSameQueryIgnoresMBQLShape(t *testing.T) {
	legacy := map[string]any{
		"database": 1,
		"type":     "query",
		"query": map[string]any{
			"source-table": 2,
			"aggregation":  []any{[]any{"count"}},
		},
	}
	stored := map[string]any{
		"database": 1,
		"lib/type": "mbql/query",
		"stages": []any{map[string]any{
			"lib/type":     "mbql.stage/mbql",
			"source-table": 2,
			"aggregation":  []any{[]any{"count", map[string]any{"lib/uuid": "abc"}}},
		}},
	}
	if !sameQuery(stored, legacy) {
		t.Fatal("the stored count query was treated as a different card")
	}
}

func TestFilterChangeIsADifferentQuery(t *testing.T) {
	base := map[string]any{
		"database": 1,
		"stages": []any{map[string]any{
			"source-table": 2,
			"aggregation":  []any{[]any{"count", map[string]any{"lib/uuid": "abc"}}},
		}},
	}
	filtered := map[string]any{
		"database": 1,
		"stages": []any{map[string]any{
			"source-table": 2,
			"aggregation":  []any{[]any{"count"}},
			"filters":      []any{[]any{"=", map[string]any{"lib/uuid": "x"}, []any{"field", map[string]any{}, 14}, "Widget"}},
		}},
	}
	if sameQuery(base, filtered) {
		t.Fatal("an added filter was ignored")
	}
}

func TestChartDimensionChangeIsVisible(t *testing.T) {
	before := map[string]any{"graph.dimensions": []any{"CATEGORY"}, "graph.metrics": []any{"count"}}
	after := map[string]any{"graph.dimensions": []any{"STATE"}, "graph.metrics": []any{"count"}}
	if vizSignature(before) == vizSignature(after) {
		t.Fatal("a dimension change was ignored")
	}
	withUUID := map[string]any{"graph.dimensions": []any{"CATEGORY"}, "graph.metrics": []any{"count"}, "lib/uuid": "nope"}
	if vizSignature(before) != vizSignature(withUUID) {
		t.Fatal("an untouched chart was treated as changed")
	}
}
