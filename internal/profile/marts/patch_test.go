package marts

import (
	"strings"
	"testing"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/metabase"
)

func TestPlaceholderRewritesTableAndField(t *testing.T) {
	query := map[string]any{
		"stages": []any{
			map[string]any{
				"aggregation": []any{
					[]any{"sum", map[string]any{}, []any{"field", map[string]any{}, "{{field:reporting_orders.order_status}}"}},
				},
			},
		},
	}
	out := mustBlob(PatchQuery(query, "Orders", Maps()))
	if strings.Contains(out, "reporting_orders") || strings.Contains(out, "order_status") {
		t.Fatalf("legacy names remained: %s", out)
	}
	if !strings.Contains(out, "{{field:mart_orders.status}}") {
		t.Fatalf("placeholder = %s", out)
	}
}

func TestBareFieldNameIsRenamed(t *testing.T) {
	query := []any{"field", map[string]any{}, "order_status"}
	out := mustBlob(PatchQuery(query, "Orders", Maps()))
	if !strings.Contains(out, `"status"`) || strings.Contains(out, "order_status") {
		t.Fatalf("field = %s", out)
	}
}

func TestSQLRewritesTableAndColumn(t *testing.T) {
	sql := RewriteSQL(
		"SELECT order_status FROM reporting_orders WHERE reporting_orders_archive.order_status = 'open'",
		nil,
		"analytics",
		Maps(),
	)
	const want = "SELECT status FROM analytics.mart_orders WHERE reporting_orders_archive.status = 'open'"
	if sql != want {
		t.Fatalf("sql = %s", sql)
	}
}

func TestSQLLeavesAnAlreadyQualifiedTable(t *testing.T) {
	sql := RewriteSQL(
		"SELECT status FROM analytics.mart_orders",
		&metabase.Metadata{},
		"analytics",
		Maps(),
	)
	if strings.Count(sql, "analytics.") != 1 {
		t.Fatalf("schema prefix applied twice: %s", sql)
	}
}

func TestParameterSlugRenames(t *testing.T) {
	params := []any{
		map[string]any{"slug": "order_status", "name": "Order status", "type": "string/="},
		map[string]any{"slug": "region", "name": "Region", "type": "string/="},
	}
	out, ok := jsonx.Slice(PatchParameters(params, "Orders", Maps()))
	if !ok {
		t.Fatal("parameters were not a list")
	}
	first, _ := jsonx.Map(out[0])
	if str(first["slug"]) != "status" || str(first["name"]) != "Status" {
		t.Fatalf("renamed filter: %#v", first)
	}
	second, _ := jsonx.Map(out[1])
	if str(second["slug"]) != "region" {
		t.Fatalf("unmapped filter changed: %#v", second)
	}
}

func TestVizRenamesColumn(t *testing.T) {
	vs := map[string]any{"graph.dimensions": []any{"order_status", "region"}}
	out, _ := jsonx.Map(PatchVisualization(vs, nil, Maps()))
	dims, _ := jsonx.Slice(out["graph.dimensions"])
	if len(dims) != 2 || str(dims[0]) != "status" || str(dims[1]) != "region" {
		t.Fatalf("dimensions = %#v", dims)
	}
}

func mustBlob(v any) string {
	b, err := jsonx.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
