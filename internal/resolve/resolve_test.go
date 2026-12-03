package resolve

import (
	"strings"
	"testing"

	"metabase-templates/internal/jsonx"
	"metabase-templates/internal/mapping"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile/marts"
)

func testMeta() *metabase.Metadata {
	return &metabase.Metadata{Tables: map[string]metabase.Table{
		"mart_orders": {
			ID: 10,
			Fields: map[string]int{
				"status":       101,
				"account_name": 102,
			},
		},
		"mart_customers": {
			ID:     11,
			Fields: map[string]int{"name": 201},
		},
	}}
}

func TestApplyBindsFieldAndTable(t *testing.T) {
	ctx := &Ctx{DBID: 36, Meta: testMeta(), Maps: marts.Maps(), CardName: "by platform"}
	query := map[string]any{
		"database": "{{database}}",
		"stages": []any{
			map[string]any{
				"source-table": "{{table:reporting_orders}}",
				"aggregation": []any{
					[]any{"sum", map[string]any{}, []any{"field", map[string]any{"base-type": "type/Integer"}, "{{field:reporting_orders.order_status}}"}},
				},
			},
		},
	}
	out, err := Apply(query, ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw := mustJSON(out)
	if !strings.Contains(raw, `"database":36`) && !strings.Contains(raw, `"database": 36`) {
		t.Fatalf("database id missing: %s", raw)
	}
	root, _ := jsonx.Map(out)
	stages, _ := jsonx.Slice(root["stages"])
	stage, _ := jsonx.Map(stages[0])
	if id, _ := jsonx.Int(stage["source-table"]); id != 10 {
		t.Fatalf("source table id = %d", id)
	}
}

func TestUnresolvedFieldFailsTheCard(t *testing.T) {
	ctx := &Ctx{DBID: 36, Meta: testMeta(), Maps: marts.Maps(), CardName: "missing", Mode: Strict}
	_, err := Apply([]any{"field", map[string]any{}, "{{field:reporting_orders.not_a_column}}"}, ctx)
	if err == nil {
		t.Fatal("expected unresolved field")
	}
}

func TestLenientKeepsTheNode(t *testing.T) {
	ctx := &Ctx{DBID: 36, Meta: testMeta(), Maps: marts.Maps(), CardName: "viz", Mode: Lenient}
	out, err := Apply([]any{"field", map[string]any{}, "{{field:reporting_orders.not_a_column}}"}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ctx.Warnings) != 1 {
		t.Fatalf("warnings: %#v", ctx.Warnings)
	}
	list, ok := jsonx.Slice(out)
	if !ok || len(list) != 3 {
		t.Fatalf("lenient result changed shape: %#v", out)
	}
}

func TestSourceFieldAndMetricRoundTrip(t *testing.T) {
	tables := map[int]TableRef{
		2: {Name: "ORDERS", Fields: map[int]string{14: "PRODUCT_ID"}},
	}
	in := map[string]any{
		"source-field": 14,
		"aggregation": []any{
			[]any{"metric", map[string]any{}, 9},
		},
	}
	templated := Templatize(in, 1, tables)
	root, _ := jsonx.Map(templated)
	if root["source-field"] != "{{field:ORDERS.PRODUCT_ID}}" {
		t.Fatalf("source-field = %#v", root["source-field"])
	}
	ctx := &Ctx{
		DBID: 2,
		Meta: &metabase.Metadata{Tables: map[string]metabase.Table{
			"ORDERS": {ID: 20, Fields: map[string]int{"PRODUCT_ID": 140}},
		}},
		Maps:    mapping.Empty(),
		CardIDs: map[int]int{9: 90},
	}
	bound, err := Apply(templated, ctx)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := jsonx.Map(bound)
	if id, _ := jsonx.Int(out["source-field"]); id != 140 {
		t.Fatalf("source-field id = %#v", out["source-field"])
	}
	aggs, _ := jsonx.Slice(out["aggregation"])
	clause, _ := jsonx.Slice(aggs[0])
	if id, _ := jsonx.Int(clause[2]); id != 90 {
		t.Fatalf("metric id = %#v", clause)
	}
}

func TestLegacyFieldIDClause(t *testing.T) {
	tables := map[int]TableRef{
		10: {Name: "orders", Fields: map[int]string{101: "total"}},
	}
	in := []any{"field-id", 101}
	out := Templatize(in, 2, tables)
	list, _ := jsonx.Slice(out)
	if len(list) < 2 || list[1] != "{{field:orders.total}}" {
		t.Fatalf("templatize %#v", out)
	}
	ctx := &Ctx{
		DBID: 2,
		Meta: &metabase.Metadata{Tables: map[string]metabase.Table{
			"orders": {ID: 10, Fields: map[string]int{"total": 501}},
		}},
		Maps: mapping.Empty(),
	}
	bound, err := Apply(out, ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := jsonx.Slice(bound)
	id, _ := jsonx.Int(got[1])
	if id != 501 {
		t.Fatalf("bound %#v", bound)
	}
}

func TestTemplatizeRoundTripName(t *testing.T) {
	tables := map[int]TableRef{
		10: {Name: "reporting_monthly", Fields: map[int]string{101: "new_subscriptions"}},
	}
	in := map[string]any{
		"database": 2,
		"stages": []any{
			map[string]any{"source-table": 10},
		},
	}
	out := Templatize(in, 2, tables)
	root, _ := jsonx.Map(out)
	if root["database"] != "{{database}}" {
		t.Fatalf("database: %#v", root["database"])
	}
	stages, _ := jsonx.Slice(root["stages"])
	stage, _ := jsonx.Map(stages[0])
	if stage["source-table"] != "{{table:reporting_monthly}}" {
		t.Fatalf("table: %#v", stage["source-table"])
	}
}

func TestExemptTableKeepsTheOriginalColumn(t *testing.T) {
	set := marts.Maps()
	if got := set.Field("customer_name", "lookup_regions"); got != "customer_name" {
		t.Fatalf("exempt table renamed the column to %s", got)
	}
	if got := set.Field("customer_name", "reporting_customers"); got != "name" {
		t.Fatalf("customer column = %s", got)
	}
	if got := set.Field("customer_name", "reporting_orders"); got != "account_name" {
		t.Fatalf("per-table column = %s", got)
	}
}

func TestMappingTable(t *testing.T) {
	if got := marts.Maps().Table("reporting_orders"); got != "mart_orders" {
		t.Fatalf("table = %s", got)
	}
	if got := mapping.Empty().Table("reporting_orders"); got != "reporting_orders" {
		t.Fatalf("identity table = %s", got)
	}
}

func mustJSON(v any) string {
	raw, err := jsonx.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

func TestFilterListCardIDIsMapped(t *testing.T) {
	ctx := &Ctx{DBID: 36, Meta: testMeta(), Maps: marts.Maps(), CardName: "dash:parameters", CardIDs: map[int]int{900: 4321}}
	params := []any{map[string]any{
		"slug": "business", "values_source_type": "card",
		"values_source_config": map[string]any{"card_id": 900, "value_field": []any{"field", "business", map[string]any{"base-type": "type/Text"}}},
	}}
	got, err := Apply(params, ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := jsonx.Map(got.([]any)[0].(map[string]any)["values_source_config"])
	if id, _ := jsonx.Int(cfg["card_id"]); id != 4321 {
		t.Fatalf("card_id = %v, want 4321", cfg["card_id"])
	}
	field, _ := cfg["value_field"].([]any)
	if len(field) != 3 || field[1] != "business" {
		t.Fatalf("value_field changed: %v", cfg["value_field"])
	}
}
