package template

import "fmt"

// Init writes a one-card dashboard that counts the rows of table.
// The card uses placeholders, so bake and apply bind it to whatever database is current.
func Init(dir, table, collection string) error {
	if table == "" {
		return fmt.Errorf("pass a table name")
	}
	name := table
	dash := map[string]any{
		"name":        name,
		"description": "",
		"collection":  collection,
		"parameters":  []any{},
		"tabs":        []any{},
		"dashcards": []any{
			map[string]any{
				"card_ref":               1,
				"row":                    0,
				"col":                    0,
				"size_x":                 12,
				"size_y":                 6,
				"parameter_mappings":     []any{},
				"visualization_settings": map[string]any{},
			},
		},
	}
	card := map[string]any{
		"original_id": 1,
		"name":        name,
		"display":     "table",
		"dataset_query": map[string]any{
			"database": "{{database}}",
			"type":     "query",
			"query": map[string]any{
				"source-table": "{{table:" + table + "}}",
				"aggregation":  []any{[]any{"count"}},
			},
		},
		"visualization_settings": map[string]any{},
	}
	return Write(dir, dash, []map[string]any{card})
}
