// Package marts rewrites legacy table and column names onto a dbt-style mart
// using the embedded example map. Pass a JSON file to --profile to supply your own.
package marts

import (
	_ "embed"

	"metabase-templates/internal/mapping"
	"metabase-templates/internal/metabase"
	"metabase-templates/internal/profile"
)

//go:embed maps.json
var rawMaps []byte

// Maps returns the embedded example rename tables.
func Maps() *mapping.Set {
	set, err := mapping.Parse(rawMaps)
	if err != nil {
		panic(err)
	}
	return set
}

// New builds the marts profile. schema is an optional database prefix
// written in front of renamed native-SQL tables, for example analytics.
func New(schema string) *profile.Profile {
	maps := Maps()
	return &profile.Profile{
		Name: "marts",
		Maps: maps,
		Query: func(query any, cardName string) any {
			return PatchQuery(query, cardName, maps)
		},
		SQL: func(sql string, meta *metabase.Metadata) string {
			return RewriteSQL(sql, meta, schema, maps)
		},
		Params: func(params any, dashboardName string) any {
			return PatchParameters(params, dashboardName, maps)
		},
		Viz: func(vs any, query any) any {
			return PatchVisualization(vs, query, maps)
		},
	}
}
